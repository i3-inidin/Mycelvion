// Package guardians is the way to the tools: one request on one connection to the guardian before a tool
// (K20 LLD 2.3). Whether there was a connection decides what an error means: before that nothing has left the
// unit, and after it nobody knows.
package guardians

import (
	"bytes"
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	// connectTime bounds each of the two steps to a connection.
	connectTime = 5 * time.Second
	maxHeader   = 64 << 10

	// verdict is the header that only a guardian sets.
	verdict = "Mycelvion-Guardian"
)

var (
	//go:embed generated/k20.routes.v1.json
	routesText []byte
	//go:embed generated/k20.stop.v1.json
	stopText []byte
)

var (
	routesContract = contract.MustLoad(routesText)
	stopContract   = contract.MustLoad(stopText)
)

// Identity proves this unit to the guardians and checks theirs.
type Identity interface {
	ClientTLS(component string) *tls.Config
}

// Guardians implements actions.Guardians.
type Guardians struct {
	identity  Identity
	catalogue *problem.Catalogue
}

// New returns the way to every guardian of the installation.
func New(identity Identity, catalogue *problem.Catalogue) *Guardians {
	return &Guardians{identity: identity, catalogue: catalogue}
}

// Routes implements actions.Guardians.
func (g *Guardians) Routes(ctx context.Context, connection actions.Connection) (actions.Routes, error) {
	question := actions.Request{Method: http.MethodGet, Path: "/"}
	var routes actions.Routes
	err := g.exchange(ctx, "routes", connection, question, func(response *http.Response) error {
		received, err := readRoutes(response)
		routes = received
		return err
	})
	var stop stopped
	switch {
	case err == nil:
		return routes, nil
	case errors.As(err, &stop):
		return actions.Routes{}, actions.NotTaken(g.catalogue, connection.Guardian, stop.problem)
	}
	return actions.Routes{}, g.unreachable(ctx, connection, err)
}

// Send implements actions.Guardians.
func (g *Guardians) Send(
	ctx context.Context, connection actions.Connection, request actions.Request,
) (actions.Answer, error) {
	var answer actions.Answer
	err := g.exchange(ctx, "forward", connection, request, func(response *http.Response) (err error) {
		answer, err = readAnswer(response)
		return err
	})
	var (
		stop   stopped
		behind lost
	)
	switch {
	case errors.As(err, &stop):
		return actions.Answer{Kind: actions.Stopped, Problem: stop.problem, Token: stop.token}, nil
	case err == nil:
		return answer, nil
	case errors.As(err, &behind):
		return actions.Answer{Kind: actions.Lost, Cause: behind}, nil
	}
	return actions.Answer{}, g.unreachable(ctx, connection, err)
}

// withoutAddress leaves out the address that net/url and net/http name in an error. Its path can hold parameters
// of the action, e.g. a mailbox, which no log may have.
func withoutAddress(err error) error {
	if named, is := errors.AsType[*url.Error](err); is {
		return named.Err
	}
	return err
}

// unreachable returns the problem for a guardian that nothing has reached, or that does not say its routes.
func (g *Guardians) unreachable(ctx context.Context, connection actions.Connection, err error) error {
	if known, is := problem.As(err); is {
		return known
	}
	reason := "unavailable.target"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		reason = "unavailable.deadline"
	}
	return g.catalogue.New(reason, problem.WithCause(withoutAddress(err)), problem.WithProvider(connection.Guardian))
}

// exchange sends one request, reads its answer and tells K15 how it went.
func (g *Guardians) exchange(
	ctx context.Context, operation string, connection actions.Connection, content actions.Request,
	read func(*http.Response) error,
) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return g.catalogue.New("internal.unexpected", problem.WithCause(errors.New("a request without its run")))
	}
	call.Trace = call.Trace.Next()
	if end, limited := ctx.Deadline(); limited {
		call.Deadline = end
	}
	request, err := g.request(ctx, connection, content)
	if err != nil {
		return err
	}
	call.Write(request.Header)
	step := telemetry.Step{
		Operation: operation, Peer: connection.Guardian, Run: string(call.Run), Trace: call.Trace,
		Started: time.Now(),
	}
	err = g.once(connection.Guardian, request, read)
	step.Duration, step.Code = time.Since(step.Started), g.codeOf(err)
	telemetry.From(ctx).Called(step)
	return err
}

// codeOf returns what K15 learns about the end of a request. Nobody knows what became of one without an answer
// that says something, so that is not the code for one that was never sent.
func (g *Guardians) codeOf(err error) string {
	var (
		stop   stopped
		behind lost
	)
	switch {
	case err == nil:
		return ""
	case errors.As(err, &stop):
		return stop.problem.Code
	case errors.As(err, &behind):
		return g.catalogue.Component() + ".internal.bad_response"
	}
	return g.catalogue.Component() + ".unavailable.target"
}

// request writes a request for the guardian of a connection. The unit has no way to a tool itself.
func (g *Guardians) request(
	ctx context.Context, connection actions.Connection, content actions.Request,
) (*http.Request, error) {
	base, err := url.Parse(connection.Endpoint)
	switch {
	case connection.Guardian == "":
		err = errors.New("there is no guardian before the tool")
	case err != nil:
	case base.Scheme != "https" || base.Host == "" || base.User != nil:
		err = errors.New("the endpoint is no https address")
	case base.Path != "" && base.Path != "/" || base.RawQuery != "" || base.Fragment != "":
		err = errors.New("the address of a guardian has no path and no query")
	}
	if err != nil {
		return nil, g.catalogue.New("unavailable.not_built",
			problem.WithCause(fmt.Errorf("way to the tool %s: %w", connection.Tool, withoutAddress(err))))
	}
	var body io.Reader
	if content.Body != nil {
		body = bytes.NewReader(content.Body)
	}
	address := "https://" + base.Host + content.Path
	request, err := http.NewRequestWithContext(ctx, content.Method, address, body)
	if err != nil {
		return nil, g.catalogue.New("internal.unexpected", problem.WithCause(withoutAddress(err)))
	}
	// Without it net/http cannot write the body a second time, whatever it thinks of the connection.
	request.GetBody = nil
	if content.Header != nil {
		request.Header = content.Header.Clone()
	}
	if content.Body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	return request, nil
}

// once sends a request on a connection of its own. net/http repeats a request with an Idempotency-Key by itself
// when the server closes a connection that was used before (shouldRetryRequest in its transport.go). A new one
// for each request, and only HTTP/1.1, rule that out. It follows no redirect either.
func (g *Guardians) once(guardian string, request *http.Request, read func(*http.Response) error) error {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	transport := &http.Transport{
		DialContext:            (&net.Dialer{Timeout: connectTime}).DialContext,
		TLSClientConfig:        g.identity.ClientTLS(guardian),
		TLSHandshakeTimeout:    connectTime,
		Protocols:              &protocols,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: maxHeader,
	}
	defer transport.CloseIdleConnections()
	var connected atomic.Bool
	traced := httptrace.WithClientTrace(request.Context(), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	response, err := transport.RoundTrip(request.WithContext(traced))
	switch {
	case err != nil && connected.Load():
		return lost{unread(err)}
	case err != nil:
		return fmt.Errorf("connect to %s: %w", guardian, err)
	}
	defer func() { _ = response.Body.Close() }()
	err = read(response)
	var stop stopped
	if err == nil || errors.As(err, &stop) {
		return err
	}
	return lost{err}
}
