// Tests of what the evidence chain learns about a call, and when (I-03).

package calls

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestTheChainKnowsEveryCallBeforeItsProvider(t *testing.T) {
	w := newWorld(t)
	w.answers["first"] = w.fails("unavailable.provider_failed")
	if _, code := w.embed(t.Context(), abroad("first"), candidate("home", 1)); code != "" {
		t.Fatal(code)
	}
	for index, expected := range []struct {
		entry Entry
		texts []string
	}{
		{Entry{Model: "first", Provider: "of-first", Masked: true}, []string{"text of <PERSON>"}},
		{Entry{Model: "home", Provider: "of-home", Fallbacks: 1}, []string{"text of Anna"}},
	} {
		hash, err := hashOf(expected.texts)
		if err != nil {
			t.Fatal(err)
		}
		expected.entry.Task, expected.entry.DataClass, expected.entry.Rules = "embed", "internal", "works@3"
		expected.entry.Result, expected.entry.Sent = "sent", hash
		if !reflect.DeepEqual(w.begun[index], expected.entry) {
			t.Errorf("before the call %+v, expected %+v", w.begun[index], expected.entry)
		}
		if end := w.proven[index]; end.RefersTo != placeOf(expected.entry).Form() || end.Sent != "" ||
			end.Model != expected.entry.Model || end.Fallbacks != expected.entry.Fallbacks {
			t.Errorf("the end of %s: %+v", expected.entry.Model, end)
		}
	}
}

// Without the proof that comes first nothing leaves. A call that another model had before has its end.
func TestNothingLeavesWithoutProof(t *testing.T) {
	w := newWorld(t)
	w.broken["begin small"] = w.Problems.New("halted.evidence")
	if _, code := w.embed(t.Context(), candidate("small", 1), candidate("large", 1)); code != "k10.halted.evidence" {
		t.Errorf("ends with %q", code)
	}
	w.expect("reserve 1 for small", "begin small", "release")
	w.answers["large"] = w.fails("unavailable.provider_failed")
	if _, code := w.embed(t.Context(), candidate("large", 1), candidate("small", 1)); code != "k10.halted.evidence" {
		t.Errorf("the second model: %q", code)
	}
	w.expect("reserve 1 for large", "begin large", "call large", "begin small", "release", "prove large:failed")
	if w.Health.Down("of-small") {
		t.Error("the provider is down although it was not asked")
	}
}

// The data is gone, but its end is not proven. So nobody gets the answer, and the error says what happened.
func TestWithoutProofThereIsNoAnswer(t *testing.T) {
	w := newWorld(t)
	w.broken["prove"] = w.Problems.New("halted.evidence")
	got := w.ask(t.Context(), nil, candidate("large", 5))
	w.unproven(got, "k10.halted.evidence")
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "prove large:complete")
	// A call that no provider has got is another matter.
	w.budget = 0
	if got := w.ask(t.Context(), nil, candidate("large", 5)); got.failure == nil ||
		got.failure.Code != "k10.halted.evidence" || got.failure.Evidence != nil {
		t.Errorf("nothing has left: %+v", got.failure)
	}
	w.expect("reserve 5 for large", "prove :refused")
}

// unproven checks the error of a call to the model large of which the caller got no answer for want of proof.
func (w *world) unproven(got outcome, origin string) {
	w.t.Helper()
	if got.Answer != nil || got.failure == nil || got.failure.Code != "k10.halted.call_unproven" ||
		got.failure.First().Code != origin || got.failure.Evidence == nil ||
		*got.failure.Evidence != placeOf(Entry{Model: "large"}) {
		w.t.Errorf("answer %+v, error %+v", got.Answer, got.failure)
	}
}

// The access of a person can end while a model works. K10 writes the end on its own account then.
func TestTheTokenEndsBeforeTheCall(t *testing.T) {
	w := newWorld(t)
	refusal := w.Problems.New("forbidden.denied")
	w.broken["prove"] = fmt.Errorf("%w: %w", ErrToken, refusal)
	call := callctx.NewCall("operations")
	call.Token = &callctx.Token{ID: wire.NewID()}
	ctx, end := callctx.With(t.Context(), call)
	defer end()
	w.unproven(w.ask(ctx, nil, candidate("large", 5)), refusal.Code)
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large", "prove large:complete",
		"prove alone large:complete")
	if !slices.Equal(w.ends(), []string{"complete"}) || w.proven[0].RefersTo != placeOf(w.begun[0]).Form() {
		t.Errorf("the end %+v", w.proven)
	}
	// The agent has got no answer, so its step is not done.
	w.step = agentStep(t)
	if _, code := w.embed(ctx, candidate("large", 5)); code != "k10.halted.call_unproven" {
		t.Errorf("the step ends with %q", code)
	}
	w.expect("reserve 5 for large", "begin large", "call large", "commit 5 for large",
		"prove large:complete step:done", "prove alone large:complete step:failed")
}

// Somebody leaves while the chain writes that a provider gets their call. Nothing is sent, and the entry gets its
// end all the same.
func TestACallerLeavesBeforeTheProviderIsAsked(t *testing.T) {
	w := newWorld(t)
	ctx, leave := context.WithCancel(t.Context())
	w.writing = leave
	if _, code := w.embed(ctx, candidate("large", 5), candidate("small", 1)); code != "k10.internal.unexpected" {
		t.Errorf("ends with %q", code)
	}
	w.expect("reserve 5 for large", "begin large", "release", "prove large:stopped")
	if end := w.proven[0]; end.Reason != "cancelled" || end.RefersTo != placeOf(w.begun[0]).Form() || end.Cents != nil {
		t.Errorf("the end %+v", end)
	}
}

// The access of an agent can end after its step has begun and before a provider gets anything. The step has a
// result then, too. For a person there is nothing to prove.
func TestTheTokenEndsBeforeAnythingIsSent(t *testing.T) {
	w := newWorld(t)
	w.budget = 0
	w.broken["prove"] = fmt.Errorf("%w: %w", ErrToken, w.Problems.New("forbidden.denied"))
	call := callctx.NewCall("operations")
	call.Token = &callctx.Token{ID: wire.NewID()}
	ctx, end := callctx.With(t.Context(), call)
	defer end()
	if _, code := w.embed(ctx, candidate("large", 5)); code != "k10.forbidden.denied" {
		t.Errorf("a person gets %q", code)
	}
	w.expect("reserve 5 for large", "prove :refused")
	w.step = agentStep(t)
	if _, code := w.embed(ctx, candidate("large", 5)); code != "k10.forbidden.denied" {
		t.Errorf("an agent gets %q", code)
	}
	w.expect("reserve 5 for large", "prove :refused step:refused", "prove alone :refused step:refused")
}
