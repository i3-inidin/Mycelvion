// Tests of the way of a call through its candidates.

package calls

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

func TestTheFirstModelAnswers(t *testing.T) {
	w := newWorld(t)
	done, _ := w.embed(t.Context(), candidate("large", 5), candidate("small", 1))
	w.expect("reserve 5 for large", "call large", "commit 5 for large", "prove large:complete")
	expected := Done{
		Model: "large", Provider: "of-large", Usage: Usage{Input: 1_000, Cents: 5},
		Evidence: wire.EvidenceRef{Sequence: 1},
	}
	if done == nil || *done != expected {
		t.Errorf("done %+v", done)
	}
}

func TestAnotherModelFollows(t *testing.T) {
	w := newWorld(t)
	w.answers["large"] = w.fails("unavailable.provider_failed")
	done, _ := w.embed(t.Context(), candidate("large", 5), candidate("small", 1))
	// What was reserved for the first one is enough for the second.
	w.expect("reserve 5 for large", "call large", "call small", "commit 1 for small",
		"prove large:failed small:complete")
	if done == nil || done.Fallbacks != 1 || done.Evidence.Sequence != 2 {
		t.Errorf("done %+v", done)
	}
	w.answers["small"] = w.fails("unavailable.provider_failed")
	_, code := w.embed(t.Context(), candidate("small", 1), candidate("large", 5))
	if code != "k10.unavailable.providers" {
		t.Errorf("without any answer: %s", code)
	}
	w.expect("reserve 1 for small", "call small", "release", "reserve 5 for large", "call large", "release",
		"prove small:failed large:failed")
}

func TestThreeModelsAreEnough(t *testing.T) {
	w := newWorld(t)
	for _, model := range []string{"a", "b", "c", "d"} {
		w.answers[model] = w.fails("unavailable.credential")
	}
	_, code := w.embed(t.Context(), candidate("a", 1), candidate("b", 1), candidate("c", 1), candidate("d", 1))
	if code != "k10.unavailable.providers" || len(w.proven) != 3 {
		t.Errorf("%s after %d models", code, len(w.proven))
	}
}

// What went wrong at a provider decides whether another one may try, and what the breaker learns.
func TestWhatFollowsFromAFailure(t *testing.T) {
	for _, test := range []struct {
		reason string
		busy   time.Duration
		// passes says that another model follows; down after how many calls the provider is.
		passes bool
		down   int
	}{
		{"unavailable.provider_timeout", 0, true, 3},
		{"unavailable.provider_failed", 0, true, 3},
		{"unavailable.provider_busy", 0, true, 3},
		{"unavailable.provider_busy", time.Minute, true, 1},
		{"unavailable.credential", 0, true, 0},
		{"unavailable.not_built", 0, true, 0},
		{"forbidden.provider_host", 0, true, 0},
		{"halted.keys", 0, true, 0},
		{"invalid.model_input", 0, false, 0},
		{"unavailable.deadline", 0, false, 0},
		{"unavailable.overloaded", 0, false, 0},
		{"unavailable.providers", 0, false, 0}, // the adapter does not answer
		{"halted.halt", 0, false, 0},
		{"internal.unexpected", 0, false, 0},
	} {
		t.Run(test.reason, func(t *testing.T) {
			w := newWorld(t)
			w.answers["large"] = w.fails(test.reason, problem.WithRetryAfter(test.busy))
			down := 0
			for call := range 4 {
				_, code := w.embed(t.Context(), candidate("large", 5), candidate("small", 1))
				if passed := code == ""; passed != test.passes || (!passed && code != "k10."+test.reason) {
					t.Fatalf("the call ends with %q", code)
				}
				if w.Health.Down("of-large") && down == 0 {
					down = call + 1
				}
			}
			if down != test.down {
				t.Errorf("the provider is down after %d calls, expected %d", down, test.down)
			}
		})
	}
}

func TestAProviderThatIsDownIsLeftOut(t *testing.T) {
	w := newWorld(t)
	w.answers["large"] = w.fails("unavailable.provider_busy", problem.WithRetryAfter(time.Minute))
	w.embed(t.Context(), candidate("large", 5))
	if _, code := w.embed(t.Context(), candidate("large", 5)); code != "k10.unavailable.providers" {
		t.Errorf("refused with %s", code)
	}
	w.expect("prove :refused")
	entry := w.proven[0]
	if entry.Reason != "unavailable.providers" || !slices.Equal(entry.LeftOut, []string{"health:large"}) {
		t.Errorf("entry %+v", entry)
	}
}

func TestABudgetLeavesTheCheaperModels(t *testing.T) {
	w := newWorld(t)
	w.budget = 2
	three := []routing.Candidate{candidate("large", 5), candidate("other", 5), candidate("small", 1)}
	if _, code := w.embed(t.Context(), three...); code != "" {
		t.Fatal(code)
	}
	w.expect("reserve 5 for large", "reserve 1 for small", "call small", "commit 1 for small", "prove small:complete")
	if named := w.proven[0].LeftOut; !slices.Equal(named, []string{"budget:large", "budget:other"}) {
		t.Errorf("left out %v", named)
	}
	w.budget = 0
	if _, code := w.embed(t.Context(), three...); code != "k10.forbidden.budget" {
		t.Errorf("refused with %s", code)
	}
	w.expect("reserve 5 for large", "reserve 1 for small", "prove :refused")
	w.broken["reserve"] = w.Problems.New("halted.provider")
	if _, code := w.embed(t.Context(), three...); code != "k10.halted.provider" {
		t.Errorf("without K16: %s", code)
	}
	w.expect("reserve 5 for large")
}

func TestPersonalDataNeedsAMask(t *testing.T) {
	w := newWorld(t)
	abroad := candidate("abroad", 1, "internal", "confidential")
	if _, code := w.embed(t.Context(), abroad); code != "k10.unavailable.masking" {
		t.Errorf("refused with %s", code)
	}
	w.expect("prove :refused")
	if done, _ := w.embed(t.Context(), abroad, candidate("home", 1)); done == nil || done.Model != "home" {
		t.Errorf("done %+v", done)
	}
}

func TestWithoutProofThereIsNoAnswer(t *testing.T) {
	w := newWorld(t)
	w.broken["prove"] = w.Problems.New("halted.evidence")
	if _, code := w.embed(t.Context(), candidate("large", 5)); code != "k10.halted.evidence" {
		t.Errorf("ends with %q", code)
	}
	w.expect("reserve 5 for large", "call large", "commit 5 for large", "prove large:complete")
}

func TestWaitingHasAnEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.answers["a"], w.answers["c"] = w.hangs, w.hangs
		for _, test := range []struct {
			second answer
			code   string
			ends   []string
		}{
			// Both providers had their time, and none is left for a third one.
			{w.hangs, "k10.unavailable.providers", []string{
				"failed unavailable.provider_timeout", "failed unavailable.provider_timeout",
			}},
			// The third one has only what is left of the whole time, which is not its fault.
			{func(context.Context) error {
				time.Sleep(50 * time.Second)
				return w.Problems.New("unavailable.provider_failed")
			}, "k10.unavailable.deadline", []string{
				"failed unavailable.provider_timeout", "failed unavailable.provider_failed",
				"stopped unavailable.deadline",
			}},
		} {
			w.answers["b"] = test.second
			began := time.Now()
			_, code := w.embed(t.Context(), candidate("a", 1), candidate("b", 1), candidate("c", 1))
			if took := time.Since(began); code != test.code || took != 2*time.Minute {
				t.Errorf("%s after %s, expected %s", code, took, test.code)
			}
			ends := make([]string, len(w.proven))
			for index, entry := range w.proven {
				ends[index] = string(entry.Result) + " " + entry.Reason
			}
			if !slices.Equal(ends, test.ends) {
				t.Errorf("evidence %v, expected %v", ends, test.ends)
			}
		}
	})
}

// A call can end for a reason that is not the provider's.
func TestTheEndOfACallIsNoFaultOfTheProvider(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.answers["large"] = w.hangs
		call := callctx.NewCall("operations")
		call.Deadline = time.Now().Add(time.Second)
		inTime, end := callctx.With(t.Context(), call)
		defer end()
		halted, halt := context.WithCancelCause(t.Context())
		time.AfterFunc(2*time.Second, func() { halt(w.Problems.New("halted.halt")) })
		waiting, leave := context.WithCancel(t.Context())
		time.AfterFunc(3*time.Second, leave)
		for _, test := range []struct {
			ctx          context.Context
			code, reason string
		}{
			{inTime, "k10.unavailable.deadline", "unavailable.deadline"},
			{halted, "k10.halted.halt", "halted.halt"},
			{waiting, "k10.internal.unexpected", "cancelled"},
		} {
			_, code := w.embed(test.ctx, candidate("large", 5), candidate("small", 1))
			w.expect("reserve 5 for large", "call large", "release", "prove large:stopped")
			if code != test.code || w.proven[0].Reason != test.reason {
				t.Errorf("%s, evidence %+v", code, w.proven)
			}
		}
		if w.Health.Down("of-large") {
			t.Error("the provider is down although it did nothing wrong")
		}
	})
}

// The server records nothing for a caller that has left, and knows it by the error.
func TestNobodyIsToldWhenTheCallerHasLeft(t *testing.T) {
	w := newWorld(t)
	w.answers["large"] = w.hangs
	ctx, leave := context.WithCancel(t.Context())
	leave()
	_, _, err := w.Engine.Embed(ctx, &Plan{
		call:  Call{Call: routing.Call{Task: "embed"}},
		route: routing.Route{Candidates: []routing.Candidate{candidate("large", 5)}},
	}, []string{"text"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
}

func TestALongListSaysWhatIsMissing(t *testing.T) {
	left := slices.Repeat([]routing.LeftOut{{Model: "m", Reason: "rule"}}, maxNamed)
	if named := names(left); len(named) != maxNamed || named[maxNamed-1] != "rule:m" {
		t.Errorf("a full list ends with %q", named[len(named)-1])
	}
	if named := names(append(left, left...)); len(named) != maxNamed || named[maxNamed-1] != "more:201" {
		t.Errorf("a longer list has %d places and ends with %q", len(named), named[len(named)-1])
	}
}
