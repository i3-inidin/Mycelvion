// Tests of the work: its steps, and what becomes of it when one of them fails.

package derivation_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
)

// all are the steps of a derivation.
var all = []string{
	"content", "read content text/plain", "describe", "put 1 Rules", "hold a.txt", "prove w.derivative",
	"save 1 of revision 3 in 1", "order embed 3", "hide [old]", "retire [old]", "finish derive",
}

func TestPassagesAreInForceOnlyWithTheirProof(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.work(t, time.Second)
		parts.expect(t, all...)
		made := parts.saved
		if made == nil || made.Evidence.Sequence != 5 || !made.Complete || made.Generator != "tika/4+passages/1" ||
			made.Inputs[0].Ref() != string(parts.object.ID)+"@3" {
			t.Errorf("saved %+v", made)
		}
	})
}

func TestAnItemWithoutTextHasNoPassages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		empty, picture := newParts(), newParts()
		empty.text.Blocks = nil
		picture.revision.MediaType = "image/png"
		rest := []string{
			"hold a.txt", "save 0 of revision 3 in 1", "order embed 3", "hide [old]", "retire [old]", "finish derive",
		}
		for parts, first := range map[*standIns][]string{empty: all[:2], picture: nil} {
			parts.work(t, time.Second)
			parts.expect(t, slices.Concat(first, rest)...)
			if parts.saved != nil {
				t.Errorf("a derivative without text: %+v", parts.saved)
			}
		}
	})
}

func TestWhatIsMissingHoldsUpAllWork(t *testing.T) {
	for place, step := range []string{
		"content", "read", "describe", "put", "hold", "prove", "save", "order", "hide", "retire",
	} {
		synctest.Test(t, func(t *testing.T) {
			parts := newParts()
			parts.faults[step] = problems.New("halted.provider")
			parts.work(t, 4*time.Second)
			parts.expect(t, all[:place+1]...)
			excused := knowledge.Setback{Failure: "k09.halted.provider", Pause: 5 * time.Second, Excused: true}
			if !slices.Equal(parts.setbacks, []knowledge.Setback{excused}) {
				t.Errorf("%s: %+v", step, parts.setbacks)
			}
			// However long it takes, no attempt is lost, and in the end everything is done.
			parts.work(t, time.Hour)
			parts.faults[step] = nil
			parts.steps = nil
			parts.work(t, 6*time.Second)
			parts.expect(t, all...)
		})
	}
}

func TestNobodyWorksDuringAHalt(t *testing.T) {
	for _, place := range []string{"gate", "take"} {
		synctest.Test(t, func(t *testing.T) {
			parts := newParts()
			parts.faults[place] = problems.New("halted.halt")
			parts.work(t, time.Hour)
			parts.expect(t)
			delete(parts.faults, place)
			parts.work(t, time.Second)
			parts.expect(t, all...)
		})
	}
}

func TestWorkThatFailsIsTriedFiveTimes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.faults["read"] = errors.New("nobody knows why")
		var setbacks []knowledge.Setback
		for _, pause := range []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute, 2 * time.Hour, 0} {
			setbacks = append(setbacks, knowledge.Setback{
				Failure: "k09.internal.unexpected", Pause: pause, Final: pause == 0,
			})
		}
		parts.work(t, 24*time.Hour)
		if !slices.Equal(parts.setbacks, setbacks) {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
	})
}

func TestAnUnreadableOriginalIsNotTriedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.faults["read"] = errors.Join(errors.New("status 422"), derivation.ErrUnreadable)
		parts.work(t, 24*time.Hour)
		if !slices.Equal(parts.setbacks, []knowledge.Setback{{Failure: "unreadable", Final: true}}) {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
	})
}

func TestWorkThatNeverEndsCountsAsAnAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.meanwhile = func(ctx context.Context) { <-ctx.Done() }
		parts.faults["read"] = problems.New("unavailable.deadline")
		parts.work(t, 10*time.Minute-time.Second)
		late := knowledge.Setback{Failure: "k09.unavailable.deadline", Pause: time.Minute}
		if !slices.Equal(parts.setbacks, []knowledge.Setback{late}) {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
		// The unit ended several times over this work, and nobody has put it back.
		parts.queue[0].Attempt, parts.queue[0].due, parts.steps = 5, time.Time{}, nil
		parts.work(t, time.Second)
		parts.expect(t)
		if last := parts.setbacks[len(parts.setbacks)-1]; !last.Final {
			t.Errorf("setback %+v", last)
		}
	})
}

func TestTheEndOfTheUnitCostsNoAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.meanwhile = func(ctx context.Context) { <-ctx.Done() }
		parts.faults["read"] = context.Canceled
		parts.work(t, time.Second)
		if len(parts.setbacks) != 1 || !parts.setbacks[0].Excused || parts.setbacks[0].Pause != 0 {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
	})
}

func TestAPanicDoesNotEndTheWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.meanwhile = func(context.Context) { panic("a strange document") }
		parts.work(t, time.Second)
		if len(parts.setbacks) != 1 || parts.setbacks[0].Failure != "k09.internal.unexpected" {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
	})
}

func TestWhoeverComesTooLateChangesNothing(t *testing.T) {
	first := append(slices.Clone(all[:4]), "hold a.txt")
	for name, wanted := range map[string]struct {
		change func(parts *standIns)
		rest   []string
	}{
		"deletion":     {func(p *standIns) { p.object = nil }, []string{"hide 1 new"}},
		"new revision": {func(p *standIns) { p.object.Revision = 4 }, []string{"hide 1 new"}},
		"other title":  {func(p *standIns) { p.object.Described = "sha256:1" }, all[8:10]},
		"other format": {func(p *standIns) { p.revision.MediaType = "text/html" }, all[8:10]},
	} {
		synctest.Test(t, func(t *testing.T) {
			parts := newParts()
			parts.meanwhile = func(context.Context) { wanted.change(parts) }
			parts.work(t, time.Second)
			if expected := slices.Concat(first, wanted.rest, all[10:]); !slices.Equal(parts.steps, expected) {
				t.Errorf("%s: %q", name, parts.steps)
			}
		})
	}
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.object.Revision = 4
		parts.work(t, time.Second)
		parts.expect(t, "finish derive")
	})
}

func TestARemovalIsNeverGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newParts()
		parts.kind, parts.queue[0].Work, parts.queue[0].Revision = knowledge.Remove, knowledge.Remove, 0
		parts.faults["delete"] = errors.New("nobody knows why")
		parts.work(t, 24*time.Hour)
		if last := parts.setbacks[len(parts.setbacks)-1]; len(parts.setbacks) < 10 || last.Final || last.Excused {
			t.Errorf("%d setbacks, the last is %+v", len(parts.setbacks), last)
		}
		parts.faults, parts.steps = nil, nil
		parts.work(t, 2*time.Hour)
		parts.expect(t, "clear 1", "clear 2", "keep nothing in 2", "delete sales/a/1", "delete sales/a/2", "removed",
			"finish remove")
	})
}
