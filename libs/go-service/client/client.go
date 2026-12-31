// Package client calls other components by contract (ADR-0042). It sends the mandatory context,
// checks every answer against the provider's contract, keeps the origin of an error when it passes
// one on, and shows the one predefined reaction: at most one repeat, only when the provider says
// after which time a repeat can succeed. It never answers in place of the provider.
package client

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

const (
	standardTimeout = 10 * time.Second
	maxAnswer       = 16 << 20
)

// Tokens returns an access token for a provider when a person or an agent is behind a call, with
// the key the token is bound to.
type Tokens interface {
	Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error)
}

// Provider describes the component that is called.
type Provider struct {
	// Workload is the name in the provider's certificate, e.g. k13.
	Workload string
	// Address is an https address without a path.
	Address  string
	Contract *contract.Contract
	// Failure is the reason the caller reports when this provider fails, e.g. halted.evidence for
	// K13. Empty means unavailable.provider.
	Failure string
	// Timeout bounds one call; zero means ten seconds. The deadline of the run can be earlier.
	Timeout time.Duration
}

// Client calls one provider.
type Client struct {
	provider  Provider
	http      *http.Client
	catalogue *problem.Catalogue
	tokens    Tokens
}

// New creates a client. The transport proves the caller's identity and checks the provider's name
// (identity.Transport); the catalogue is the caller's own. Tokens may be nil when the provider is
// called without a person or agent only.
func New(provider Provider, transport http.RoundTripper, catalogue *problem.Catalogue, tokens Tokens) *Client {
	if provider.Failure == "" {
		provider.Failure = "unavailable.provider"
	}
	if provider.Timeout == 0 {
		provider.Timeout = standardTimeout
	}
	return &Client{
		provider:  provider,
		catalogue: catalogue,
		tokens:    tokens,
		http: &http.Client{
			Transport: transport,
			// A component never sends its caller to another place.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Timeout returns how long a call waits for the provider when the run leaves it more time.
func (c *Client) Timeout() time.Duration {
	return c.provider.Timeout
}

// Input holds the parts of a request. Body is encoded as JSON; Raw is sent as it is.
type Input struct {
	Path      map[string]string
	Query     url.Values
	Header    http.Header
	Body      any
	Raw       []byte
	MediaType string
}

// Output is a checked answer.
type Output struct {
	Status int
	Header http.Header
	Body   []byte
}

// Call sends a request and decodes the answer into out, which may be nil. Every error is a problem
// of the caller's own catalogue; the provider's code is its origin or its newest hop.
func (c *Client) Call(ctx context.Context, id string, input Input, out any) (*Output, error) {
	operation, call, err := c.prepare(ctx, id, &input)
	if err != nil {
		return nil, err
	}
	output, err := c.once(ctx, operation, call, input)
	if wait, repeat := waitOnce(operation, input, err); repeat {
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(wait):
			output, err = c.once(ctx, operation, call, input)
		}
	}
	if err != nil {
		return nil, err
	}
	if out != nil && len(output.Body) > 0 {
		if err := json.Unmarshal(output.Body, out); err != nil {
			return nil, c.badResponse(operation, err)
		}
	}
	return output, nil
}

// prepare finds the operation and the run of a call and encodes its body.
func (c *Client) prepare(
	ctx context.Context, id string, input *Input,
) (*contract.Operation, callctx.Call, error) {
	operation, found := c.provider.Contract.Operation(id)
	call, inRun := callctx.From(ctx)
	if !found || !inRun {
		return nil, call, c.catalogue.New("internal.unexpected",
			problem.WithCause(fmt.Errorf("call of %s without its contract or its run", id)))
	}
	if err := input.encode(); err != nil {
		return nil, call, c.catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	return operation, call, nil
}

// waitOnce says whether the one predefined repeat is due: the provider named a time after which it
// can succeed, and repeating the request cannot do anything twice.
func waitOnce(operation *contract.Operation, input Input, err error) (time.Duration, bool) {
	failure, isProblem := problem.As(err)
	if !isProblem {
		return 0, false
	}
	received, fromProvider := problem.As(failure.Unwrap())
	safe := operation.Method == http.MethodGet || input.Header.Get("Idempotency-Key") != ""
	if !fromProvider || !safe || !received.Retryable || received.RetryAfter <= 0 {
		return 0, false
	}
	return received.RetryAfter, true
}

// encode turns the body into JSON once, so that a repeat sends the same bytes.
func (i *Input) encode() error {
	if i.Body == nil {
		return nil
	}
	encoded, err := json.Marshal(i.Body, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	i.Raw, i.MediaType = encoded, "application/json"
	return nil
}

// once sends a request one time within the time limit of the provider.
func (c *Client) once(
	ctx context.Context, operation *contract.Operation, call callctx.Call, input Input,
) (*Output, error) {
	ctx, cancel := context.WithTimeout(ctx, c.provider.Timeout)
	defer cancel()
	var output *Output
	err := measured(ctx, c.provider.Workload, operation, call, func(call callctx.Call) error {
		var err error
		output, err = c.exchange(ctx, operation, call, input)
		return err
	})
	return output, err
}

// measured carries out a call as a step of its own in the run and reports it.
func measured(
	ctx context.Context, provider string, operation *contract.Operation, call callctx.Call,
	work func(call callctx.Call) error,
) error {
	call.Trace = call.Trace.Next()
	step := telemetry.Step{
		Operation: operation.ID, Peer: provider, Run: string(call.Run), Trace: call.Trace, Started: time.Now(),
	}
	err := work(call)
	step.Duration = time.Since(step.Started)
	if failure, isProblem := problem.As(err); isProblem {
		step.Code = failure.Code
		if failure.Origin != nil {
			step.Origin = failure.Origin.Code
		}
	}
	telemetry.From(ctx).Called(step)
	return err
}

// exchange sends a request and checks the answer.
func (c *Client) exchange(
	ctx context.Context, operation *contract.Operation, call callctx.Call, input Input,
) (*Output, error) {
	response, err := c.send(ctx, operation, call, input)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode >= http.StatusBadRequest {
		return nil, c.passOn(ctx, operation, response)
	}
	body, err := c.body(ctx, operation, response)
	if err != nil {
		return nil, err
	}
	return &Output{Status: response.StatusCode, Header: response.Header, Body: body}, nil
}

// body reads an answer and checks it against the contract.
func (c *Client) body(
	ctx context.Context, operation *contract.Operation, response *http.Response,
) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer+1))
	if err != nil {
		return nil, c.unreachable(ctx, err)
	}
	if len(body) > maxAnswer {
		return nil, c.badResponse(operation, fmt.Errorf("more than %d bytes", maxAnswer))
	}
	if err := operation.CheckResponse(response.StatusCode, response.Header.Get("Content-Type"), body); err != nil {
		return nil, c.badResponse(operation, err)
	}
	return body, nil
}

// send builds and sends the request. The deadline it states is never later than the caller's own.
func (c *Client) send(
	ctx context.Context, operation *contract.Operation, call callctx.Call, input Input,
) (*http.Response, error) {
	target, err := operation.URL(input.Path, input.Query)
	if err != nil {
		return nil, c.catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	address, body := c.provider.Address+target, bytes.NewReader(input.Raw)
	request, err := http.NewRequestWithContext(ctx, operation.Method, address, body)
	if err != nil {
		return nil, c.catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	for name, values := range input.Header {
		request.Header[name] = values
	}
	if len(input.Raw) > 0 {
		request.Header.Set("Content-Type", input.MediaType)
	}
	if end, limited := ctx.Deadline(); limited {
		call.Deadline = end
	}
	call.Write(request.Header)
	if err := c.authorize(ctx, request, operation, call); err != nil {
		return nil, err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return nil, c.unreachable(ctx, err)
	}
	return response, nil
}

// authorize adds a token when the operation needs one, or takes one and a person or agent is behind
// the call.
func (c *Client) authorize(
	ctx context.Context, request *http.Request, operation *contract.Operation, call callctx.Call,
) error {
	class := operation.Callers()
	needed := class == contract.PersonOrAgent || (class == contract.ComponentOrPerson && call.Token != nil)
	if !needed {
		return nil
	}
	if c.tokens == nil {
		return c.catalogue.New("internal.unexpected",
			problem.WithCause(fmt.Errorf("%s needs an access token, but there is no source of tokens", operation.ID)))
	}
	token, key, err := c.tokens.Token(ctx, call, c.provider.Contract.Component())
	if err != nil {
		return c.catalogue.From(err)
	}
	if err := callctx.Authorize(ctx, request, token, key); err != nil {
		return c.catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	return nil
}
