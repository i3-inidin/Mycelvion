// What both directions of a companion have in common: the limits, the measurement, and the answers of
// the companion itself.

package companion

import (
	"context"
	"errors"
	"net/http"
	"net/http/httputil"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

// The directions name what a companion does in the measurements and in the evidence chain; the
// operations of a program are no contract of ours.
const (
	inward  = "companion"
	outward = "companion.outbound"
)

// answerTime is what is left for an answer when the time of a request is over.
const answerTime = 5 * time.Second

// passage is one direction through a companion. Each has places of its own, so that a program can
// still make its calls while its users keep it busy.
type passage struct {
	settings  *Settings
	direction string
	places    chan struct{}
}

func newPassage(settings *Settings, direction string) *passage {
	return &passage{settings: settings, direction: direction, places: make(chan struct{}, settings.InFlight)}
}

// trip is one request on its way through a companion.
type trip struct {
	caller, provider string
	// refused is the code with which the companion itself has answered, empty if it has not.
	refused string
}

// tripKey is the key under which a request carries its trip.
type tripKey struct{}

// tripOf returns the trip of a request that a passage carries.
func tripOf(r *http.Request) *trip {
	found, _ := r.Context().Value(tripKey{}).(*trip)
	return found
}

// proxy returns the handler that passes requests on over a connection, as rewrite says.
func (p *passage) proxy(way http.RoundTripper, rewrite func(*httputil.ProxyRequest)) http.Handler {
	return &httputil.ReverseProxy{
		Transport: way, Rewrite: rewrite, ErrorHandler: p.failed, ErrorLog: server.ConnectionLog(p.settings.Log),
	}
}

// carry takes a request through the companion and measures it. Next is nil when the caller has no
// right to the way.
func (p *passage) carry(w http.ResponseWriter, r *http.Request, current *trip, next http.Handler) {
	step := telemetry.Step{Operation: p.direction, Peer: current.caller, Started: time.Now()}
	reporter := telemetry.From(r.Context())
	report := reporter.Served
	if p.direction == outward {
		step.Peer, report = current.provider, reporter.Called
	}
	// A request counts as failed until it is through: when the other side breaks its answer off, the
	// proxy ends this function without a return.
	step.Code = p.settings.Catalogue.New("unavailable.provider").Code
	defer func() {
		known, _ := p.settings.Catalogue.Entry(step.Code)
		step.Duration, step.Alert = time.Since(step.Started), known.Alert
		report(step)
	}()
	p.pass(w, r.WithContext(context.WithValue(r.Context(), tripKey{}, current)), next)
	step.Code = current.refused
}

// pass gives a request to next within the limits, or answers it with a problem.
func (p *passage) pass(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if next == nil {
		p.answer(w, r, p.refuse(r))
		return
	}
	if r.ContentLength > p.settings.BodyLimit {
		p.answer(w, r, p.settings.Catalogue.New("invalid.request"))
		return
	}
	select {
	case p.places <- struct{}{}:
		defer func() { <-p.places }()
	default:
		p.answer(w, r, p.settings.Catalogue.New("unavailable.overloaded"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), p.settings.Time)
	defer cancel()
	limits, end := http.NewResponseController(w), time.Now().Add(p.settings.Time)
	if err := errors.Join(limits.SetReadDeadline(end), limits.SetWriteDeadline(end.Add(answerTime))); err != nil {
		p.answer(w, r, p.settings.Catalogue.New("internal.unexpected", problem.WithCause(err)))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, p.settings.BodyLimit)
	next.ServeHTTP(w, r.WithContext(ctx))
}

// refuse records that somebody wanted a way that no description gives them and returns what they get
// to know.
func (p *passage) refuse(r *http.Request) *problem.Problem {
	refusal := p.settings.Catalogue.New("forbidden.edge")
	if p.settings.Recorder == nil {
		return refusal
	}
	call, err := callctx.Read(r.Header)
	if err != nil {
		// Requests to a program normally carry no context of ours; the refusal gets a run of its own.
		call = callctx.NewCall("operations")
	}
	call.Deadline = time.Time{}
	ctx, cancel := callctx.With(context.WithoutCancel(r.Context()), call)
	defer cancel()
	written, err := p.settings.Recorder.Refused(ctx, server.Refusal{
		Operation: p.direction, Caller: tripOf(r).caller, Code: refusal.Code,
	})
	if err != nil {
		return p.settings.Catalogue.From(err)
	}
	refusal.Evidence = &written
	return refusal
}

// failed answers a request that the other side did not.
func (p *passage) failed(w http.ResponseWriter, r *http.Request, err error) {
	code := "unavailable.provider"
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		code = "invalid.request"
	}
	p.answer(w, r, p.settings.Catalogue.New(code, problem.WithCause(err)))
}

// answer sends a problem of the companion itself and leaves its exact reason in the log.
func (p *passage) answer(w http.ResponseWriter, r *http.Request, failure *problem.Problem) {
	current := tripOf(r)
	current.refused = failure.Code
	log := p.settings.Log.With("caller", current.caller, "provider", current.provider)
	log.Warn("request not passed on", "code", failure.Code, "error", failure.Error())
	if err := problem.Write(w, failure); err != nil {
		log.Info("answer not received", "error", err)
	}
}
