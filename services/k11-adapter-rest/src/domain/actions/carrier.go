// The order in which an action is prepared and sent, and what each answer means.

package actions

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// The headers in which a guardian gets the proofs of an action (K20 LLD 2.1).
	permitHeader, receiptHeader = "Mycelvion-Action-Token", "Mycelvion-Receipt"

	// forwarding is the name that a guardian gives a request to its tool.
	forwarding = "forward"

	// least is the time that has to be left for an action that is sent: for the connection, for the guardian,
	// which keeps a second for the tool, and for the answer. Later nobody would learn what became of it.
	least = 2 * time.Second
)

// Carrier carries out actions.
type Carrier struct {
	Guardians   Guardians
	Credentials Credentials
	Catalogue   *problem.Catalogue
	Log         *slog.Logger
	// Owner is the name of this unit, under which K18 has its credentials.
	Owner string
}

// Check does everything that Perform does before it sends.
func (c *Carrier) Check(ctx context.Context, planned Planned) error {
	if err := planned.isBuilt(); err != nil {
		return c.refusal(err)
	}
	_, err := c.prepare(ctx, planned)
	return err
}

// Perform sends an action once. An error means that nothing has left the unit; whatever the tool may have seen
// has an outcome.
func (c *Carrier) Perform(ctx context.Context, decided Decided) (Outcome, error) {
	if err := decided.isBuilt(); err != nil {
		return Outcome{}, c.refusal(err)
	}
	if len(decided.Bodies) > 0 {
		return Outcome{}, c.refusal(noContents)
	}
	if decided.Token == "" || decided.Receipt == "" {
		return Outcome{}, c.Catalogue.New("invalid.request",
			problem.WithDetail("a guardian needs the action token and the receipt"))
	}
	ready, err := c.prepare(ctx, decided.Planned)
	if err != nil {
		return Outcome{}, err
	}
	header := ready.request.Header
	header.Set(permitHeader, decided.Token)
	header.Set(receiptHeader, decided.Receipt)
	if name := ready.routes.IdempotencyHeader; name != "" {
		header.Set(name, decided.Key)
	}
	if name := ready.routes.CorrelationHeader; name != "" {
		header.Set(name, string(decided.Correlation))
	}
	if end, limited := ctx.Deadline(); limited && time.Until(end) < least {
		return Outcome{}, c.Catalogue.New("unavailable.deadline")
	}
	answer, err := c.Guardians.Send(ctx, decided.Connection, ready.request)
	if err != nil {
		return Outcome{}, err
	}
	return c.outcome(ctx, decided, answer)
}

// ready is a request that only lacks its proofs.
type ready struct {
	routes  Routes
	request Request
}

// prepare writes the request for an action. The routes are asked for again each time, because a guardian may
// have got others since the last action.
func (c *Carrier) prepare(ctx context.Context, planned Planned) (ready, error) {
	routes, err := c.Guardians.Routes(ctx, planned.Connection)
	if err != nil {
		return ready{}, err
	}
	request, err := routes.request(planned)
	if err != nil {
		return ready{}, c.refusal(err)
	}
	ref := c.credential(planned.Connection)
	value, err := c.Credentials.Value(ctx, ref)
	switch {
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ready{}, c.Catalogue.New("unavailable.deadline", problem.WithCause(err))
	case err != nil:
		return ready{}, err
	case !fitsHeader(value):
		return ready{}, c.Catalogue.New("unavailable.credential",
			problem.WithCause(errors.New(ref+" has characters that no header carries")))
	}
	request.Header.Set(routes.CredentialHeader, value)
	return ready{routes, request}, nil
}

// credential returns the reference to the credential of a tool. Its value is the whole content of the header.
func (c *Carrier) credential(connection Connection) string {
	return "secret/" + c.Owner + "/" + connection.Tool
}

// fitsHeader reports whether a credential can be sent as it is. Go and the guardian would cut off a space at
// one of its ends.
func fitsHeader(value string) bool {
	breaks := func(letter rune) bool { return letter < ' ' || letter > '~' }
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsFunc(value, breaks)
}

// refusal returns the problem for an action that has no request.
func (c *Carrier) refusal(err error) error {
	var parameter unfit
	if errors.As(err, &parameter) {
		return c.Catalogue.New("invalid.parameters", problem.WithDetail(parameter.Error()))
	}
	var different mismatch
	if errors.As(err, &different) {
		return c.Catalogue.New("unavailable.not_built", problem.WithCause(err))
	}
	return c.Catalogue.New("invalid.parameters", problem.WithCause(err))
}

// outcome says what an answer means.
func (c *Carrier) outcome(ctx context.Context, decided Decided, answer Answer) (Outcome, error) {
	switch {
	case answer.Kind == Forwarded:
		if answer.Status == http.StatusUnauthorized {
			c.Credentials.Refused(c.credential(decided.Connection))
		}
		state := stateOf(answer.Status, decided.Connection.IdempotencyHeader != "")
		return Outcome{State: state, Status: strconv.Itoa(answer.Status)}, nil
	case answer.Kind == Stopped && answer.Problem != nil:
		if answer.Token == decided.Correlation && isBlock(answer.Problem) {
			return Outcome{State: Blocked, Block: &Block{Reason: reasonOf(answer.Problem), Token: answer.Token}}, nil
		}
		return Outcome{}, NotTaken(c.Catalogue, decided.Connection.Guardian, answer.Problem)
	}
	c.Log.WarnContext(ctx, "nobody knows what became of an action", "tool", decided.Connection.Tool,
		"error", answer.Cause)
	return Outcome{State: Unresolved}, nil
}

// stateOf says what the status of a tool means. Only a success that is complete confirms an action. A 5xx can
// come from a proxy after the tool has acted, 202 says that the work comes later, 207 that a part of it may have
// failed, and 408 that somebody has lost patience. A tool with an idempotency key says 409 also while an earlier
// request with the same key is still at work, so it does not mean that nothing happens.
func stateOf(status int, keyed bool) State {
	switch {
	case status == http.StatusAccepted, status == http.StatusMultiStatus, status == http.StatusRequestTimeout,
		keyed && status == http.StatusConflict:
		return Unresolved
	case status >= 200 && status < 300:
		return Done
	case status >= 400 && status < 500:
		return Failed
	}
	return Unresolved
}

// isBlock reports whether a guardian has judged the action. It also refuses a sender that it does not know,
// and that says nothing about the action. An answer without the token of the action is no block either: the
// guardian could not read the token, so the event that proves a block never comes, but nothing was sent.
func isBlock(received *problem.Problem) bool {
	stranger := received.HasReason("forbidden.edge") || received.HasReason("forbidden.identity")
	return received.Class == problem.Forbidden && !stranger
}

// reasonOf returns the last part of a code, which is what the guardian calls the reason of a block.
func reasonOf(received *problem.Problem) string {
	return received.Code[strings.LastIndex(received.Code, ".")+1:]
}

// NotTaken returns the problem for a request that a guardian did not take, and that is no judgement about it.
func NotTaken(catalogue *problem.Catalogue, guardian string, received *problem.Problem) error {
	reason := "unavailable.target"
	if received.Class == problem.Halted {
		reason = "halted.provider"
	}
	return catalogue.New(reason, problem.Via(guardian, forwarding, received),
		problem.WithRetryAfter(received.RetryAfter))
}
