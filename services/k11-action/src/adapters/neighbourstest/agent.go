// Who asks K11 in the tests.

package neighbourstest

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Anna is a person.
	Anna wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	// Clerk is her agent.
	Clerk wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp51"
	// Area is where both work.
	Area wire.Area = "default"
	// Mailbox is the target of the step: one that the area shares.
	Mailbox = "smtp:mailbox/agents"
	// OwnMailbox is that of whoever the action is for.
	OwnMailbox = "smtp:mailbox/self"
	// Runtime is the thumbprint of the key of the agent's runtime.
	Runtime = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
	// Purpose is what Anna wants the agent to do it for.
	Purpose = "act-on-behalf"
)

// StepToken returns the claims of the agent's token for an attempt of a step in a new plan.
func StepToken(attempt int) callctx.Token {
	return callctx.Token{
		ID: wire.NewID(), Subject: Anna, Actor: &callctx.Actor{Subject: Clerk, Runtime: wire.NewID()}, Area: Area,
		Delegation: wire.NewID(), Autonomy: "supervised", Confirmation: callctx.Confirmation{Thumbprint: Runtime},
		Step:    &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: attempt, Target: Mailbox},
		Expires: time.Now().Add(3 * time.Minute).Unix(),
	}
}

// Within returns the context of a call with a token, which ends with the test.
func Within(t *testing.T, token callctx.Token) context.Context {
	t.Helper()
	call := callctx.NewCall(Purpose)
	call.Caller, call.Token = "k06-proxy", &token
	ctx, cancel := callctx.With(t.Context(), call)
	t.Cleanup(cancel)
	return ctx
}
