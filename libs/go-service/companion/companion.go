// Package companion stands in front of a program that is not ours. Most such programs cannot take part
// in the TLS of the installation, because they know no certificates with ML-DSA (K18 LLD 5.1). The
// companion has the identity of the program, lets in only the workloads that use it, and passes their
// requests on over a way that no other unit can reach.
package companion

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

// The standard limits of a program.
const (
	standardInFlight = 64
	standardBody     = 64 << 20
	standardTime     = 2 * time.Minute
	probeTime        = 2 * time.Second
	// answerTime is what is left for an answer when the time of the program is over.
	answerTime = 5 * time.Second
	// operation names the entrance in the log and in the evidence chain; the program's own operations
	// are no contract of ours.
	operation = "companion"
)

// CallerHeader tells the program which workload sends a request. The companion takes the name from the
// certificate of the caller and replaces whatever the caller has written there.
const CallerHeader = "Mycelvion-Caller"

// Settings describe one program and who may use it.
type Settings struct {
	// Target is where the program listens, e.g. http://127.0.0.1:9200. Whoever runs the program makes
	// sure that only the companion reaches this address.
	Target *url.URL
	// Callers are the workloads that use the program.
	Callers   []string
	Catalogue *problem.Catalogue
	// Recorder writes into the evidence chain who was refused; without one only the log has it.
	Recorder server.Recorder
	Log      *slog.Logger
	// InFlight bounds the requests at a time, BodyLimit the size of one and Time how long one may take;
	// zero means the standard value.
	InFlight  int
	BodyLimit int64
	Time      time.Duration
}

// Companion is the handler of the unit in front of the program.
type Companion struct {
	settings  Settings
	slots     chan struct{}
	transport *http.Transport
	proxy     *httputil.ReverseProxy
}

// New checks the settings and prepares the way to the program.
func New(settings Settings) (*Companion, error) {
	target := settings.Target
	if target == nil || target.Scheme != "http" || target.Host == "" || target.Path != "" || target.User != nil {
		return nil, errors.New("the address of the program is not of the form http://host:port")
	}
	if len(settings.Callers) == 0 {
		return nil, errors.New("no unit uses the program")
	}
	if settings.InFlight == 0 {
		settings.InFlight = standardInFlight
	}
	if settings.BodyLimit == 0 {
		settings.BodyLimit = standardBody
	}
	if settings.Time == 0 {
		settings.Time = standardTime
	}
	made := &Companion{
		settings: settings, slots: make(chan struct{}, settings.InFlight),
		transport: &http.Transport{MaxIdleConnsPerHost: settings.InFlight, DisableCompression: true},
	}
	made.proxy = &httputil.ReverseProxy{
		Transport: made.transport, ErrorHandler: made.failed,
		ErrorLog: server.ConnectionLog(settings.Log),
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			// The signature of a request to an S3 store covers the name that the caller has used.
			request.Out.Host = request.In.Host
			peer, _ := identity.Peer(request.In.TLS)
			request.Out.Header.Set(CallerHeader, peer.Component)
		},
	}
	return made, nil
}

// AllowsAnonymous implements unit.Handler: every caller needs a certificate.
func (c *Companion) AllowsAnonymous() bool { return false }

// Provides implements unit.Handler: what the program answers is not a contract of ours.
func (c *Companion) Provides() []*contract.Contract { return nil }

// Probe returns a condition for the health of the unit: the program answers a request for the path,
// and not with an error of its own.
func (c *Companion) Probe(path string) func() error {
	question := *c.settings.Target
	question.Path = path
	address := question.String()
	return func() error {
		ctx, cancel := context.WithTimeout(context.Background(), probeTime)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return fmt.Errorf("prepare the question to the program: %w", err)
		}
		response, err := c.transport.RoundTrip(request)
		if err != nil {
			return fmt.Errorf("the program does not answer: %w", err)
		}
		defer func() { _ = response.Body.Close() }()
		if response.StatusCode >= http.StatusInternalServerError {
			return fmt.Errorf("the program answers with status %d", response.StatusCode)
		}
		return nil
	}
}

// outcomeKey is the key under which a request carries the code of its refusal.
type outcomeKey struct{}

// ServeHTTP implements http.Handler.
func (c *Companion) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer, _ := identity.Peer(r.TLS)
	step := telemetry.Step{Operation: operation, Peer: peer.Component, Started: time.Now()}
	// A request counts as failed until it is through: when the program breaks its answer off, the
	// proxy ends this function without a return.
	code := c.settings.Catalogue.New("unavailable.provider").Code
	defer func() {
		step.Code, step.Duration = code, time.Since(step.Started)
		telemetry.From(r.Context()).Served(step)
	}()
	refused := ""
	c.serve(w, r.WithContext(context.WithValue(r.Context(), outcomeKey{}, &refused)))
	code = refused
}

// serve lets a request through to the program or refuses it.
func (c *Companion) serve(w http.ResponseWriter, r *http.Request) {
	if peer, known := identity.Peer(r.TLS); !known || !slices.Contains(c.settings.Callers, peer.Component) {
		c.answer(w, r, c.refuse(r, peer.Component))
		return
	}
	if r.ContentLength > c.settings.BodyLimit {
		c.answer(w, r, c.settings.Catalogue.New("invalid.request"))
		return
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		c.answer(w, r, c.settings.Catalogue.New("unavailable.overloaded"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), c.settings.Time)
	defer cancel()
	limits, end := http.NewResponseController(w), time.Now().Add(c.settings.Time)
	if err := errors.Join(limits.SetReadDeadline(end), limits.SetWriteDeadline(end.Add(answerTime))); err != nil {
		c.answer(w, r, c.settings.Catalogue.New("internal.unexpected", problem.WithCause(err)))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, c.settings.BodyLimit)
	c.proxy.ServeHTTP(w, r.WithContext(ctx))
}

// refuse records that a workload without a right came to the program and returns what it gets to know.
func (c *Companion) refuse(r *http.Request, caller string) *problem.Problem {
	refusal := c.settings.Catalogue.New("forbidden.edge")
	if c.settings.Recorder == nil {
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
	written, err := c.settings.Recorder.Refused(ctx, server.Refusal{
		Operation: operation, Caller: caller, Code: refusal.Code,
	})
	if err != nil {
		return c.settings.Catalogue.From(err)
	}
	refusal.Evidence = &written
	return refusal
}

// failed answers a request that the program did not.
func (c *Companion) failed(w http.ResponseWriter, r *http.Request, err error) {
	code := "unavailable.provider"
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		code = "invalid.request"
	}
	c.answer(w, r, c.settings.Catalogue.New(code, problem.WithCause(err)))
}

// answer sends a problem of the companion itself and leaves its exact reason in the log.
func (c *Companion) answer(w http.ResponseWriter, r *http.Request, failure *problem.Problem) {
	peer, _ := identity.Peer(r.TLS)
	if refused, inside := r.Context().Value(outcomeKey{}).(*string); inside {
		*refused = failure.Code
	}
	c.settings.Log.Warn("request not passed on", "caller", peer.Component, "code", failure.Code,
		"error", failure.Error())
	if err := problem.Write(w, failure); err != nil {
		c.settings.Log.Info("answer not received", "caller", peer.Component, "error", err)
	}
}
