// Package steps lets a call of an agent be the step that its signed task plan names, and only once
// (K10 LLD 3.3, ADR-0020).
package steps

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The assistant asks models for a step of its own with tokens that K02 derives from that of the step
// (K02 LLD part 2, 4.1).
const (
	assistant       = "k05"
	assistantAsks   = "s-k05"
	assistantTarget = "k05:"
)

// Tokens remembers for all instances together which step tokens were used.
type Tokens interface {
	// Use reports whether this is the first use of a token. It expires at the given time.
	Use(ctx context.Context, id wire.ID, expires time.Time) (bool, error)
}

// Step is the step that a call carries out. A call of a person has none, and then the functions of the
// missing step do nothing.
type Step struct {
	token *callctx.Token
	// fits says that the call is what the step names.
	fits bool
	// began is when the token was used, and refusal why that did not let the call go on.
	began   time.Time
	refusal string
}

// Of returns the step of a call, or nothing if no agent is behind it. The target is what the step of an
// agent has to name. A derived token names the step of the assistant instead, and only the assistant
// can use it.
func Of(call callctx.Call, target string) *Step {
	token := call.Token
	if _, agent := token.Agent(); !agent {
		return nil
	}
	fits := token.Actor.Subject.IsAgent() && token.Step.Target == target
	if token.Step.Derived > 0 {
		fits = call.Caller == assistant && token.Actor.Subject == assistantAsks &&
			strings.HasPrefix(token.Step.Target, assistantTarget)
	}
	return &Step{token: token, fits: fits}
}

// Begin uses the token and reports whether the call may go on. From then on the step has a result,
// whatever becomes of the call. An error means that the token is not used.
func (s *Step) Begin(ctx context.Context, tokens Tokens) (bool, error) {
	if s == nil {
		return true, nil
	}
	first, err := tokens.Use(ctx, s.token.ID, time.Unix(s.token.Expires, 0))
	if err != nil {
		return false, err
	}
	s.began = time.Now()
	switch {
	case !first:
		s.refusal = "token_consumed"
	case !s.fits:
		s.refusal = "step_mismatch"
	}
	return s.refusal == "", nil
}

// Entry has the fields of t.step.
type Entry struct {
	Plan     wire.ID `json:"plan"`
	Number   int     `json:"step"`
	Attempt  int     `json:"attempt"`
	Token    wire.ID `json:"jti"`
	Result   string  `json:"result"`
	Reason   string  `json:"reason,omitzero"`
	Duration int64   `json:"duration_ms"`
}

// End returns the entry about the step for the way in which the call ended; nil means with an answer.
// There is none for a step that has not begun, or that the assistant has to answer for.
func (s *Step) End(failure *problem.Problem) *Entry {
	if s == nil || s.began.IsZero() || s.token.Step.Derived > 0 {
		return nil
	}
	entry := &Entry{
		Plan: s.token.Step.Plan, Number: s.token.Step.Number, Attempt: s.token.Step.Attempt, Token: s.token.ID,
		Duration: time.Since(s.began).Milliseconds(),
	}
	if entry.Result, entry.Reason = outcome(failure); s.refusal != "" {
		entry.Result, entry.Reason = "refused", s.refusal
	}
	return entry
}

// outcome translates the end of a call. An agent may try a step that has failed once more, but not one
// that was refused (K02 LLD part 2, 5).
func outcome(failure *problem.Problem) (result, reason string) {
	switch {
	case failure == nil:
		return "done", ""
	case failure.Class == problem.Forbidden:
		return "refused", "not_executed"
	case failure.Class == problem.Halted:
		return "failed", "halted"
	case failure.HasReason("unavailable.deadline"), errors.Is(failure, context.Canceled),
		strings.HasSuffix(failure.First().Code, ".unavailable.provider_timeout"):
		// Somebody waits no longer: the caller for K10, or K10 for the provider.
		return "failed", "timeout"
	case failure.Class == problem.Internal:
		return "failed", "internal"
	}
	return "failed", "target_error"
}
