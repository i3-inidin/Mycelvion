// Purpose, run, trace and deadline of a call: reading, writing and passing on.

package callctx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The headers of interface catalogue 3 and ADR-0042.
const (
	HeaderPurpose  = "Mycelvion-Purpose"
	HeaderRun      = "Mycelvion-Run"
	HeaderTrace    = "Traceparent"
	HeaderDeadline = "Mycelvion-Deadline"
)

// ErrContext is wrapped by every error about a missing or malformed context header.
var ErrContext = errors.New("mandatory call context")

var (
	purposePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)
	tracePattern   = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)
)

// Trace is a W3C trace context without vendor state. It holds no content.
type Trace struct {
	ID string
	// Parent is the step of the run that led to this one, empty for the first; Span is this step.
	Parent string
	Span   string
	Flags  string
}

// Next returns the trace of a step that follows from this one, e.g. a call to another component.
func (t Trace) Next() Trace {
	return Trace{ID: t.ID, Parent: t.Span, Span: randomHex(8), Flags: t.Flags}
}

// Call is the context of one call.
type Call struct {
	// Caller is the workload name in the caller's certificate, e.g. k09-connector-graph; empty for
	// an anonymous call. It comes from the connection, never from a header.
	Caller  string
	Purpose string
	Run     wire.ID
	Trace   Trace
	// Deadline is the time until which the caller can use the answer; zero when none was given.
	Deadline time.Time
	// Area is the one that a component acts in on its own account, where a token has to say it. Without it
	// K02 takes the first area that it lists for the component. It is not in the headers of a call.
	Area wire.Area
	// Token is set when a person or an agent is behind the call.
	Token *Token
}

// NewCall starts a run: a question, an action or a background job.
func NewCall(purpose string) Call {
	return Call{
		Purpose: purpose,
		Run:     wire.NewID(),
		Trace:   Trace{ID: randomHex(16), Span: randomHex(8), Flags: "00"},
	}
}

// Read returns the context in the headers of a request. Purpose, run and trace are mandatory.
func Read(header http.Header) (Call, error) {
	purpose, err := single(header, HeaderPurpose)
	if err != nil {
		return Call{}, err
	}
	if len(purpose) > 64 || !purposePattern.MatchString(purpose) {
		return Call{}, fmt.Errorf("%s is malformed: %w", HeaderPurpose, ErrContext)
	}
	runText, err := single(header, HeaderRun)
	if err != nil {
		return Call{}, err
	}
	run, err := wire.ParseID(runText)
	if err != nil {
		return Call{}, fmt.Errorf("%s: %w: %w", HeaderRun, ErrContext, err)
	}
	traceText, err := single(header, HeaderTrace)
	if err != nil {
		return Call{}, err
	}
	trace, err := parseTrace(traceText)
	if err != nil {
		return Call{}, err
	}
	call := Call{Purpose: purpose, Run: run, Trace: trace}
	if len(header.Values(HeaderDeadline)) > 0 {
		text, err := single(header, HeaderDeadline)
		if err != nil {
			return Call{}, err
		}
		deadline, err := wire.ParseTimestamp(text)
		if err != nil {
			return Call{}, fmt.Errorf("%s: %w: %w", HeaderDeadline, ErrContext, err)
		}
		call.Deadline = deadline.Time
	}
	return call, nil
}

// Write sets the headers for a call to the next component, which becomes a step below this one. The
// token is not passed on: it is bound to its audience and to the caller's key.
func (c Call) Write(header http.Header) {
	header.Set(HeaderPurpose, c.Purpose)
	header.Set(HeaderRun, string(c.Run))
	header.Set(HeaderTrace, "00-"+c.Trace.ID+"-"+c.Trace.Span+"-"+c.Trace.Flags)
	if !c.Deadline.IsZero() {
		header.Set(HeaderDeadline, wire.At(c.Deadline).String())
	}
}

// contextKey is the key of a Call in a context.
type contextKey struct{}

// With returns a context that carries the call and ends at its deadline.
func With(ctx context.Context, call Call) (context.Context, context.CancelFunc) {
	ctx = context.WithValue(ctx, contextKey{}, call)
	if call.Deadline.IsZero() {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, call.Deadline)
}

// OnOwnAccount returns a context for a call that a component makes for itself in the same run: without
// the token of the person or agent behind the run. The callee then decides by the certificate.
func OnOwnAccount(ctx context.Context) (context.Context, context.CancelFunc) {
	call, inRun := From(ctx)
	if !inRun || call.Token == nil {
		return context.WithCancel(ctx)
	}
	call.Token = nil
	return With(ctx, call)
}

// From returns the call a context carries.
func From(ctx context.Context) (Call, bool) {
	call, found := ctx.Value(contextKey{}).(Call)
	return call, found
}

// single returns a header that must be there exactly once.
func single(header http.Header, name string) (string, error) {
	values := header.Values(name)
	if len(values) != 1 || values[0] == "" {
		return "", fmt.Errorf("%s is missing or given %d times: %w", name, len(values), ErrContext)
	}
	return values[0], nil
}

// parseTrace reads a traceparent header.
func parseTrace(text string) (Trace, error) {
	match := tracePattern.FindStringSubmatch(text)
	if match == nil || strings.Trim(match[1], "0") == "" || strings.Trim(match[2], "0") == "" {
		return Trace{}, fmt.Errorf("%s is malformed: %w", HeaderTrace, ErrContext)
	}
	return Trace{ID: match[1], Parent: match[2], Span: randomHex(8), Flags: match[3]}, nil
}

// randomHex returns random bytes in hexadecimal.
func randomHex(size int) string {
	raw := make([]byte, size)
	_, _ = rand.Read(raw) // never fails (crypto/rand)
	return hex.EncodeToString(raw)
}
