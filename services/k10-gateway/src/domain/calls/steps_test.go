// Tests of what a call has to do with the token behind it: the step of an agent, and its end.

package calls

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// anyToken lets every token be new.
type anyToken struct{}

func (anyToken) Use(context.Context, wire.ID, time.Time) (bool, error) { return true, nil }

// agentStep returns a step of an agent whose token is used.
func agentStep(t *testing.T) *steps.Step {
	t.Helper()
	step := steps.Of(callctx.Call{Caller: "k06-proxy", Token: &callctx.Token{
		Actor: &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}, Step: &callctx.Step{Target: "k10:some"},
	}}, "k10:some")
	if goesOn, err := step.Begin(t.Context(), anyToken{}); !goesOn || err != nil {
		t.Fatal(goesOn, err)
	}
	return step
}

// The step of an agent is proven together with its call, and the caller gets the entry about the model.
func TestAStepEndsWithItsCall(t *testing.T) {
	w := newWorld(t)
	w.step = agentStep(t)
	done, code := w.embed(t.Context(), candidate("large", 5))
	if code != "" || done.Evidence.Sequence != 1 {
		t.Errorf("ends with %q, %+v", code, done)
	}
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "prove large:complete step:done")
	w.step = agentStep(t)
	w.answers["large"] = w.fails("unavailable.provider_failed")
	if _, code := w.embed(t.Context(), candidate("large", 5)); code != "k10.unavailable.providers" {
		t.Errorf("ends with %q", code)
	}
	w.expect("reserve 5 for large", "begin large", "call large", "release", "prove large:failed step:failed")
}

// Nothing can be proven for a caller whose token has expired. So a call ends before that, and does not
// begin when it is too late.
func TestACallEndsBeforeItsToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.says["large"] = func(ctx context.Context, _ func(Part) error) error { return w.hangs(ctx) }
		began := time.Now()
		w.until = began.Add(15 * time.Second)
		for _, expected := range []string{"stopped unavailable.deadline", "refused unavailable.deadline"} {
			got := w.ask(t.Context(), nil, candidate("large", 5))
			if got.failure == nil || got.failure.Code != "k10.unavailable.deadline" ||
				!slices.Equal(w.ends(), []string{expected}) || time.Since(began) != 10*time.Second {
				t.Errorf("ends after %s with %v, evidence %v", time.Since(began), got.failure, w.ends())
			}
		}
	})
}
