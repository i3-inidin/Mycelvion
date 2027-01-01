// Failures of a call as problems of the caller: the origin stays, and nothing is answered in place of
// the provider (ADR-0042).

package client

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Declared is an error answer whose form the contract describes itself instead of using a problem,
// such as those of the token endpoint (RFC 6749). It is the cause of the error Call returns.
type Declared struct {
	Status int
	Body   []byte
	// Problem is the same error as a problem, if the form has it in its field problem.
	Problem *problem.Problem
}

// Error implements error without the content of the answer.
func (d *Declared) Error() string {
	text := fmt.Sprintf("answer with status %d", d.Status)
	if d.Problem != nil {
		text += ": " + d.Problem.Error()
	}
	return text
}

// carried returns the problem in an answer that has a form of its own, or nothing. The answer matches the
// contract already, and a form that has no such field, or something else in it, says nothing about the way.
func carried(body []byte) *problem.Problem {
	var form struct {
		Problem jsontext.Value `json:"problem"`
	}
	if json.Unmarshal(body, &form) != nil {
		return nil
	}
	received, err := problem.Decode(form.Problem)
	if err != nil {
		return nil
	}
	return received
}

// unreachable reports a provider that did not answer, or time that ran out. It leaves out the address
// that net/http names, because the query of a request can hold values that no log may have.
func (c *Client) unreachable(ctx context.Context, err error) error {
	var sent *url.Error
	if errors.As(err, &sent) {
		err = sent.Err
	}
	if call, inRun := callctx.From(ctx); inRun && !call.Deadline.IsZero() && !time.Now().Before(call.Deadline) {
		return c.catalogue.New("unavailable.deadline", problem.WithCause(err))
	}
	return c.failed(c.provider.Failure, fmt.Errorf("%s did not answer: %w", c.provider.Workload, err))
}

// badResponse reports an answer that does not match the contract; it is not used.
func (c *Client) badResponse(operation *contract.Operation, err error) error {
	return c.failed("internal.bad_response", fmt.Errorf("%s, %s: %w", c.provider.Workload, operation.ID, err))
}

// failed returns a problem that names the provider as the component that has failed.
func (c *Client) failed(reason string, err error) error {
	return c.catalogue.New(reason, problem.WithProvider(c.provider.Workload), problem.WithCause(err))
}

// passOn reports the error answer of the provider.
func (c *Client) passOn(ctx context.Context, operation *contract.Operation, response *http.Response) error {
	if !strings.HasPrefix(response.Header.Get("Content-Type"), problem.ContentType) {
		return c.declared(ctx, operation, response)
	}
	// An answer that ends in the middle is none: the provider has stopped, or the time was over.
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return c.unreachable(ctx, err)
	}
	whole := *response
	whole.Body = io.NopCloser(bytes.NewReader(body))
	received, err := problem.Read(&whole)
	if err != nil {
		return c.badResponse(operation, err)
	}
	return c.refused(ctx, operation, received)
}

// refused turns a problem of the provider into one of the caller, keeping origin and hops.
func (c *Client) refused(ctx context.Context, operation *contract.Operation, received *problem.Problem) error {
	reason := c.provider.Failure
	switch {
	case received.Class == problem.Forbidden:
		reason = "forbidden.denied"
	case received.Class == problem.Invalid || received.Class == problem.Conflict:
		// The caller's code decides what a refusal of its own request means; unhandled it is a defect.
		reason = "internal.unexpected"
	case received.HasReason("unavailable.not_built"):
		reason = "unavailable.not_built"
	case received.HasReason("unavailable.deadline") && endsWithRun(ctx):
		reason = "unavailable.deadline"
	case received.Class == problem.Halted && reason == "unavailable.provider":
		reason = "halted.provider"
	}
	return c.catalogue.New(reason, problem.Via(c.provider.Workload, operation.ID, received))
}

// endsWithRun reports whether a provider had as much time as the run of the caller. Otherwise it was too slow
// for the time it always gets. That is its failure, whether it says so itself or stays silent.
func endsWithRun(ctx context.Context) bool {
	call, _ := callctx.From(ctx)
	end, limited := ctx.Deadline()
	return limited && !call.Deadline.IsZero() && !end.Before(call.Deadline)
}

// declared reports an error answer in a form of the contract's own. If it has the problem as well, the way
// back to the origin goes on.
func (c *Client) declared(ctx context.Context, operation *contract.Operation, response *http.Response) error {
	body, err := c.body(ctx, operation, response)
	if err != nil {
		return err
	}
	reason := c.provider.Failure
	if response.StatusCode < http.StatusInternalServerError {
		// As with problems: what a refusal of the caller's own request means, its code decides.
		reason = "internal.unexpected"
	}
	answer := &Declared{Status: response.StatusCode, Body: body, Problem: carried(body)}
	cause := problem.WithCause(fmt.Errorf("%s, %s: %w", c.provider.Workload, operation.ID, answer))
	if answer.Problem == nil {
		return c.catalogue.New(reason, problem.WithProvider(c.provider.Workload), cause)
	}
	return c.catalogue.New(reason, problem.Via(c.provider.Workload, operation.ID, answer.Problem), cause)
}

// Received returns the provider's own answer inside an error of Call, for callers that handle a
// refusal such as a conflict themselves.
func Received(err error) (*problem.Problem, bool) {
	own, isProblem := problem.As(err)
	if !isProblem {
		return nil, false
	}
	var received *problem.Problem
	return received, errors.As(own.Unwrap(), &received)
}
