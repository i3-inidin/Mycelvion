// Package server turns contracts into a running HTTP server (I-21, ADR-0042). Every operation of a
// contract exists from the first start; one without a handler answers unavailable.not_built. For
// every request the server checks, in this order: the operation, the caller's certificate, the edge,
// the call context, the token, halts, load, and the request itself. Then the handler runs, and its
// answer is checked against the contract before it is sent.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// The standard limits; every server has limits (guideline 6).
const (
	standardBody     = 1 << 20
	standardInFlight = 256
	standardStreams  = 256
)

// Handler does the work of one operation. An error that is not a problem of the component becomes
// internal.unexpected.
type Handler func(ctx context.Context, request *Request) (*Answer, error)

// Handlers holds the handlers of one contract by operationId.
type Handlers map[string]Handler

// Provided is a contract with the operations that are built.
type Provided struct {
	Contract *contract.Contract
	Handlers Handlers
	// DuringHalt names operations that also run during a halt, because people need them to see or
	// to end it.
	DuringHalt []string
	// Forms holds the errors of operations whose contract declares a form of its own for them. Log
	// and evidence chain get the problem all the same.
	Forms map[string]Form
	// FormFor holds the forms that depend on the request, such as on the page that has sent it. They go
	// before those in Forms. The request is as the caller has sent it: nobody has checked it yet.
	FormFor map[string]func(request *http.Request) Form
	// Strangers holds the forms for callers without a certificate, who may learn less than a component.
	// Without an entry they get that of Forms.
	Strangers map[string]Form
	// Outside is for operations whose contract names a way of proof that the platform does not have,
	// such as the bearer token with which the customer's IDM pushes its people.
	Outside Outside
}

// Gate decides whether a call may start at all: the halt state of K14. It returns nil or a problem
// of class halted.
type Gate interface {
	Check(call callctx.Call) *problem.Problem
}

// Settings describe a server.
type Settings struct {
	Catalogue *problem.Catalogue
	Provided  []Provided
	// Verifier checks access tokens. It is needed as soon as one operation takes a token.
	Verifier *callctx.Verifier
	// Gate is asked before every operation. Only components that must work during a halt, or that
	// check halts themselves, have none.
	Gate Gate
	// Recorder writes the reason of a refusal into the evidence chain. Only the trust kernel below
	// the evidence chain has none.
	Recorder Recorder
	// Log gets one line per request, without content.
	Log *slog.Logger
	// Observe gets a record of every request for metrics; it may be nil.
	Observe func(Record)
	// Unknown is the reason of the refusal when no contract has the operation; empty means
	// invalid.not_found. A unit has another one as long as its component is not there yet.
	Unknown string
	// UnknownForm returns the form of that refusal for a request, or nil when it is sent as a problem. It
	// is for a unit that people open in a browser. Every such request then has a run as the reference for
	// support, but never an entry in the evidence chain, which strangers must not be able to fill.
	UnknownForm func(request *http.Request) Form
	// BodyLimit, InFlight and Streams bound the size of a request, the requests at a time and the
	// open streams; zero means the standard value.
	BodyLimit int64
	InFlight  int
	Streams   int
}

// Record describes one request without its content.
type Record struct {
	Operation string
	Caller    string
	Run       string
	Trace     callctx.Trace
	Started   time.Time
	// Status is that of the answer, or 0 when the caller left before there was one.
	Status int
	// Code is the error code, or empty.
	Code string
	// Origin is the code of the first cause when the error came from another component.
	Origin string
	// Agent is the agent whose request it was, if its token is valid.
	Agent string
	// Duration is the time until the answer was there; a stream can stay open much longer.
	Duration time.Duration

	call      callctx.Call
	operation *contract.Operation
	form      Form
}

// Server is an http.Handler for the contracts of one component.
type Server struct {
	settings Settings
	slots    chan struct{}
	streams  chan struct{}
}

// New checks the settings: every handler must belong to an operation, and a contract with tokens
// needs a verifier.
func New(settings Settings) (*Server, error) {
	for _, provided := range settings.Provided {
		named := slices.AppendSeq(slices.Clone(provided.DuringHalt), maps.Keys(provided.Handlers))
		named = slices.AppendSeq(named, maps.Keys(provided.Strangers))
		named = slices.AppendSeq(named, maps.Keys(provided.FormFor))
		for _, id := range slices.AppendSeq(named, maps.Keys(provided.Forms)) {
			if _, found := provided.Contract.Operation(id); !found {
				return nil, fmt.Errorf("%s is not in %s", id, provided.Contract.Name)
			}
		}
		for _, operation := range provided.Contract.Operations() {
			class := operation.Callers()
			takesToken := class == contract.PersonOrAgent || class == contract.ComponentOrPerson
			if takesToken && settings.Verifier == nil {
				return nil, fmt.Errorf("%s takes access tokens, but there is no verifier", operation.ID)
			}
		}
	}
	if settings.Unknown == "" {
		settings.Unknown = "invalid.not_found"
	}
	if settings.BodyLimit == 0 {
		settings.BodyLimit = standardBody
	}
	if settings.InFlight == 0 {
		settings.InFlight = standardInFlight
	}
	if settings.Streams == 0 {
		settings.Streams = standardStreams
	}
	return &Server{
		settings: settings,
		slots:    make(chan struct{}, settings.InFlight),
		streams:  make(chan struct{}, settings.Streams),
	}, nil
}

// AllowsAnonymous reports whether an operation can be called without a certificate; the TLS
// settings of the listener depend on it.
func (s *Server) AllowsAnonymous() bool {
	for _, provided := range s.settings.Provided {
		for _, operation := range provided.Contract.Operations() {
			if operation.Callers() == contract.Anonymous || provided.fromOutside(operation) {
				return true
			}
		}
	}
	return false
}

// Provides returns the contracts the server serves.
func (s *Server) Provides() []*contract.Contract {
	contracts := make([]*contract.Contract, 0, len(s.settings.Provided))
	for _, provided := range s.settings.Provided {
		contracts = append(contracts, provided.Contract)
	}
	return contracts
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	record := Record{Operation: "unknown", Started: time.Now()}
	answer, failure := s.process(w, r, &record)
	if left(r.Context(), failure) {
		record.Duration = time.Since(record.Started)
		s.report(record, nil)
		return
	}
	if run := earlierRun(answer, failure); run != "" {
		record.Run, record.call.Run = string(run), run
	}
	if failure != nil {
		failure = s.recordRefusal(r.Context(), &record, failure)
		answer = s.inOwnForm(record, failure)
	}
	record.Duration = time.Since(record.Started)
	if record.Run != "" && record.Run != r.Header.Get(callctx.HeaderRun) {
		// Whoever has not named a run learns which one the call has got, as a reference for support.
		w.Header().Set(callctx.HeaderRun, record.Run)
	}
	err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(sendTimeout))
	switch {
	case answer == nil:
		record.Status = failure.Status
		err = errors.Join(err, problem.Write(w, failure))
	case answer.Stream != nil:
		record.Status = answer.Status
		answer.setHeader(w)
		failure, err = s.stream(w, r, answer, &record)
	default:
		record.Status = answer.Status
		err = errors.Join(err, answer.send(w))
	}
	if err != nil {
		s.settings.Log.Warn("answer not sent", "run", record.Run, "error", err)
	}
	s.report(record, failure)
}

// process takes a request through all checks to its handler. Exactly one result is set. The answer has
// a place among the streams if it is one.
func (s *Server) process(
	w http.ResponseWriter, r *http.Request, record *Record,
) (*Answer, *problem.Problem) {
	provided, operation, path := s.route(r)
	if operation == nil {
		if s.settings.UnknownForm != nil {
			s.follow(r, record)
		}
		return nil, s.settings.Catalogue.New(s.settings.Unknown)
	}
	record.Operation, record.operation, record.form = operation.ID, operation, provided.form(operation.ID, r)
	call, failure := s.admit(r, provided, operation)
	record.Caller, record.Run, record.Trace = call.Caller, string(call.Run), call.Trace
	record.call = call
	if form, own := provided.Strangers[operation.ID]; own && call.Caller == "" {
		record.form = form
	}
	if failure != nil {
		return nil, failure
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, s.settings.Catalogue.New("unavailable.overloaded")
	}
	request, failure := s.read(r, operation, path)
	if failure != nil {
		return nil, failure
	}
	// The time in which a request has to come in counts no longer. HTTP/1.1 would take its end for that of
	// the caller, and an answer that takes longer would be lost. This fails only if the caller has left.
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	request.Call = call
	handler, built := provided.Handlers[operation.ID]
	if !built {
		return nil, s.settings.Catalogue.New("unavailable.not_built")
	}
	// Streams have their own limit, so that they cannot take the places of ordinary requests.
	request.place = &place{streams: s.streams, full: func() *problem.Problem {
		return s.settings.Catalogue.New("unavailable.overloaded")
	}}
	ctx, cancel := callctx.With(r.Context(), call)
	defer cancel()
	answer, failure := s.answer(ctx, handler, request)
	if failure != nil || answer.Stream == nil {
		request.place.giveBack()
		return answer, failure
	}
	answer.call, answer.gate = call, s.gate(provided, operation)
	return answer, nil
}

// form returns the form of the errors of an operation, or nil.
func (p Provided) form(operation string, request *http.Request) Form {
	if made, own := p.FormFor[operation]; own {
		return made(request)
	}
	return p.Forms[operation]
}

// follow gives a request for something unknown its form and its run. The record keeps no call, without
// which no refusal gets an entry.
func (s *Server) follow(r *http.Request, record *Record) {
	peer, known := identity.Peer(r.TLS)
	call := anonymous(r.Header, peer.Component, known)
	record.Caller, record.Run, record.Trace = call.Caller, string(call.Run), call.Trace
	record.form = s.settings.UnknownForm(r)
}

// answer runs a handler and checks what it returns.
func (s *Server) answer(ctx context.Context, handler Handler, request *Request) (*Answer, *problem.Problem) {
	answer, err := s.run(ctx, handler, request)
	if err != nil {
		return nil, s.failure(ctx, err)
	}
	if err := answer.prepare(request.Operation); err != nil {
		return nil, s.settings.Catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	if answer.Stream != nil {
		if failure := request.place.take(); failure != nil {
			return nil, failure
		}
	}
	return answer, nil
}

// route finds the operation of a request.
func (s *Server) route(r *http.Request) (Provided, *contract.Operation, map[string]string) {
	for _, provided := range s.settings.Provided {
		if operation, path, found := provided.Contract.Match(r.Method, r.URL.EscapedPath()); found {
			return provided, operation, path
		}
	}
	return Provided{}, nil, nil
}

// admit checks who is calling and in which context.
func (s *Server) admit(
	r *http.Request, provided Provided, operation *contract.Operation,
) (callctx.Call, *problem.Problem) {
	class, catalogue := operation.Callers(), s.settings.Catalogue
	peer, known := identity.Peer(r.TLS)
	if class == contract.Anonymous {
		return anonymous(r.Header, peer.Component, known), nil
	}
	if provided.fromOutside(operation) {
		return s.admitFromOutside(r, provided, operation)
	}
	if !known {
		return callctx.Call{}, catalogue.New("forbidden.identity",
			problem.WithCause(errors.New("no component certificate")))
	}
	call, err := callctx.Read(r.Header)
	call.Caller = peer.Component
	if !operation.AllowsCaller(peer.Component) {
		return call, catalogue.New("forbidden.edge")
	}
	if err != nil {
		return call, catalogue.New("invalid.context", problem.WithDetail(err.Error()), problem.WithCause(err))
	}
	if !call.Deadline.IsZero() && !time.Now().Before(call.Deadline) {
		return call, catalogue.New("unavailable.deadline")
	}
	call = inTime(call)
	if class != contract.Component {
		if failure := s.admitToken(r, class, &call); failure != nil {
			return call, failure
		}
	}
	return call, s.checkHalt(provided, operation, call)
}

// checkHalt returns the problem of a halt that stops a call, or nil.
func (s *Server) checkHalt(
	provided Provided, operation *contract.Operation, call callctx.Call,
) *problem.Problem {
	if gate := s.gate(provided, operation); gate != nil {
		return gate.Check(call)
	}
	return nil
}

// gate returns the gate of an operation, or nil for one that runs whatever is halted.
func (s *Server) gate(provided Provided, operation *contract.Operation) Gate {
	if operation.Callers() == contract.Anonymous || slices.Contains(provided.DuringHalt, operation.ID) {
		return nil
	}
	return s.settings.Gate
}

// anonymous returns the context of an operation that needs none. A component keeps its run; for
// everybody else a new run starts, so that the work behind the operation can be followed.
func anonymous(header http.Header, component string, known bool) callctx.Call {
	if known {
		if call, err := callctx.Read(header); err == nil {
			call.Caller = component
			return inTime(call)
		}
	}
	call := callctx.NewCall("system.anonymous")
	call.Caller = component
	return call
}

// admitToken verifies the access token of a call that needs or allows one.
func (s *Server) admitToken(r *http.Request, class contract.Callers, call *callctx.Call) *problem.Problem {
	ctx := r.Context()
	if !call.Deadline.IsZero() {
		limited, cancel := context.WithDeadline(ctx, call.Deadline)
		defer cancel()
		ctx = limited
	}
	token, err := s.settings.Verifier.Verify(r.WithContext(ctx))
	switch {
	case ctx.Err() != nil && errors.Is(err, context.DeadlineExceeded):
		return s.settings.Catalogue.New("unavailable.deadline", problem.WithCause(err))
	case errors.Is(err, callctx.ErrUnverifiable):
		return s.settings.Catalogue.New("halted.provider", problem.WithCause(err))
	case errors.Is(err, callctx.ErrOverloaded):
		return s.settings.Catalogue.New("unavailable.overloaded", problem.WithCause(err))
	case err != nil:
		return s.settings.Catalogue.New("forbidden.identity", problem.WithCause(err))
	case token == nil && class == contract.PersonOrAgent:
		return s.settings.Catalogue.New("forbidden.identity", problem.WithCause(errors.New("no access token")))
	}
	call.Token = token
	return nil
}

// run calls a handler.
func (s *Server) run(ctx context.Context, handler Handler, request *Request) (answer *Answer, err error) {
	err = s.protected(request.Operation, func() (err error) {
		answer, err = handler(ctx, request)
		return err
	})
	if err == nil && answer == nil {
		err = errors.New("handler returned neither an answer nor an error")
	}
	return answer, err
}

// protected runs code of the component and turns a panic into an error, so that the caller gets an
// answer and the log the place.
func (s *Server) protected(operation *contract.Operation, work func() error) (err error) {
	defer func() {
		if reason := recover(); reason != nil {
			s.settings.Log.Error("handler panicked", "operation", operation.ID,
				"reason", fmt.Sprint(reason), "stack", string(debug.Stack()))
			err = errors.New("handler panicked")
		}
	}()
	return work()
}

// report writes the log line and the record of a request.
func (s *Server) report(record Record, failure *problem.Problem) {
	attributes := []any{
		"operation", record.Operation, "caller", record.Caller, "run", record.Run,
		"trace", record.Trace.ID, "status", record.Status, "ms", record.Duration.Milliseconds(),
	}
	level, message := slog.LevelInfo, "request answered"
	if record.Status == 0 {
		message = "caller left"
	}
	if failure != nil {
		record.Code = failure.Code
		if failure.Origin != nil {
			record.Origin = failure.Origin.Code
		}
		attributes = append(attributes, "code", record.Code, "origin", record.Origin, "error", failure.Error())
		level = slog.LevelWarn
		if failure.Class == problem.Internal {
			level = slog.LevelError
		}
	}
	if token := record.call.Token; token != nil {
		agent, _ := token.Agent()
		record.Agent = string(agent)
	}
	s.settings.Log.Log(context.Background(), level, message, attributes...)
	if s.settings.Observe != nil {
		s.settings.Observe(record)
	}
}
