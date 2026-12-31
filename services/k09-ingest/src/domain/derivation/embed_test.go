// Tests of the vectors: which passages get one, what the model gateway is asked, and what happens when it
// refuses or when the item changes meanwhile.

package derivation_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// vectored are the steps by which an item of two passages gets its vectors, the first ones of its area.
var vectored = []string{
	"ask any confidential 1", "choose words/1 2", "known p1 p2", "read entries p1 p2", "ask words/1 internal 2",
	"add 2 of 2", "hold a.txt", "keep p1 p2 in 1", "prove w.derivative", "save vectors", "finish embed",
}

func TestPassagesGetTheirVectors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.work(t, time.Second)
		parts.expect(t, vectored...)
		made := parts.saved
		if made == nil || made.Kind != knowledge.VectorIndex || made.Generator != "words/1" || !made.Complete ||
			made.Evidence.Sequence != 5 || made.Inputs[0].Ref() != string(parts.object.ID)+"@3" {
			t.Errorf("saved %+v", made)
		}
		for _, call := range parts.calls {
			if call.Purpose != "ingest" || call.Area != "sales" || call.Token != nil {
				t.Errorf("the gateway is asked with %+v", call)
			}
		}
		// The first text only looks for a model, so it says nothing about the item.
		if first := parts.texts[0]; strings.Contains(first, "Rules") || strings.Contains(first, "Sentence") {
			t.Errorf("the first text is %q", first)
		}
		if !slices.Equal(parts.texts[1:], []string{"Rules\nTrips\nSentence 1.", "Rules\nTrips\nSentence 2."}) {
			t.Errorf("the texts are %q", parts.texts)
		}
	})
}

func TestOnlyPassagesWithoutAVectorAreAskedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.in.Model, parts.in.Dimensions = "words/1", 2
		parts.vectors["p1"] = true
		parts.work(t, time.Second)
		parts.expect(t, slices.Concat([]string{
			"known p1 p2", "read entries p2", "ask words/1 internal 1", "add 1 of 1",
		}, vectored[6:])...)
		again := newPassages(t, 2)
		again.in, again.vectors = parts.in, parts.vectors
		again.work(t, time.Second)
		again.expect(t, slices.Concat([]string{"known p1 p2"}, vectored[6:])...)
	})
}

func TestAnItemWithoutPassagesHasNoVectors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		never, before := newPassages(t, 0), newPassages(t, 0)
		never.work(t, time.Second)
		never.expect(t, "finish embed")
		before.in.Model = "words/1"
		before.work(t, time.Second)
		before.expect(t, "hold a.txt", "keep nothing in 1", "save vectors", "finish embed")
		if before.saved != nil {
			t.Errorf("saved %+v", before.saved)
		}
	})
}

func TestVectorsWaitForWhatIsMissing(t *testing.T) {
	for place, step := range []string{
		"ask", "choose", "known", "read entries", "", "add", "hold", "keep", "prove", "save vectors",
	} {
		if step == "" {
			continue
		}
		synctest.Test(t, func(t *testing.T) {
			parts := newPassages(t, 2)
			parts.faults[step] = problems.New("unavailable.provider")
			parts.work(t, 4*time.Second)
			parts.expect(t, vectored[:place+1]...)
			excused := knowledge.Setback{Failure: "k09.unavailable.provider", Pause: 5 * time.Second, Excused: true}
			if !slices.Equal(parts.setbacks, []knowledge.Setback{excused}) {
				t.Errorf("%s: %+v", step, parts.setbacks)
			}
			parts.faults[step] = nil
			parts.work(t, 6*time.Second)
			if last := parts.steps[len(parts.steps)-1]; last != "finish embed" || len(parts.vectors) != 2 {
				t.Errorf("%s: the last step is %s", step, last)
			}
		})
	}
}

func TestARefusalHoldsForAllItemsOfTheClass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.in.Model, parts.refused = "words/1", []string{"internal"}
		for range 2 {
			parts.queue = append(parts.queue, &waiting{Job: parts.queue[0].Job})
			parts.queue[len(parts.queue)-1].Ticket = int64(len(parts.queue))
		}
		parts.work(t, time.Second)
		// Nobody waits for the refusal, and the gateway is asked only once.
		refused := knowledge.Setback{
			Failure: "k09.forbidden.denied", Pause: 24 * time.Hour, Excused: true, Refused: parts.choice,
		}
		if len(parts.calls) != 1 || !slices.Equal(parts.setbacks, slices.Repeat([]knowledge.Setback{refused}, 3)) {
			t.Errorf("after %d questions: %+v", len(parts.calls), parts.setbacks)
		}
		parts.refused, parts.queue = nil, parts.queue[:1]
		parts.work(t, 25*time.Hour)
		if last := parts.steps[len(parts.steps)-1]; last != "finish embed" || len(parts.vectors) != 2 {
			t.Errorf("a day later the last step is %s", last)
		}
	})
}

func TestAChangeOfTheChoiceEndsARefusal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.in.Model, parts.refused = "words/1", []string{"internal"}
		// The choice changes while the gateway still answers by the one before. The next question succeeds.
		parts.answering = func(context.Context) {
			switch len(parts.calls) {
			case 1:
				parts.choice = knowledge.Choice{Change: 2}
			case 2:
				parts.refused = nil
			}
		}
		parts.work(t, time.Second)
		if len(parts.calls) != 2 || len(parts.setbacks) != 1 || parts.setbacks[0].Refused.Change != 1 {
			t.Errorf("after %d questions: %+v", len(parts.calls), parts.setbacks)
		}
		if last := parts.steps[len(parts.steps)-1]; last != "finish embed" || len(parts.vectors) != 2 {
			t.Errorf("the last step is %s", last)
		}
	})
}

func TestWithoutTheChoiceNobodyIsAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.faults["choice"] = problems.New("unavailable.provider")
		parts.work(t, time.Second)
		if len(parts.calls) != 0 || len(parts.setbacks) != 1 || !parts.setbacks[0].Excused {
			t.Errorf("after %d questions: %+v", len(parts.calls), parts.setbacks)
		}
	})
}

func TestAnItemHasTheClassThatFollowsNow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 1)
		parts.in.Model, parts.source.DataClassDefault = "words/1", "confidential"
		parts.work(t, time.Second)
		parts.expect(t, slices.Concat([]string{
			"known p1", "read entries p1", "ask words/1 confidential 1", "add 1 of 1", "hold a.txt", "keep p1 in 1",
		}, vectored[8:])...)
		unknown := newPassages(t, 1)
		unknown.in.Model, unknown.object.Label = "words/1", "Secretive"
		unknown.work(t, time.Second)
		unknown.expect(t, "known p1", "read entries p1")
		wanted := knowledge.Setback{Failure: "k09.invalid.label", Pause: 24 * time.Hour, Excused: true}
		if len(unknown.setbacks) != 1 || unknown.setbacks[0] != wanted {
			t.Errorf("setbacks %+v", unknown.setbacks)
		}
	})
}

func TestWithoutAnyModelNothingElseIsTried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 2)
		parts.refused = []string{"confidential"}
		parts.work(t, time.Second)
		parts.expect(t, "ask any confidential 1")
		if len(parts.setbacks) != 1 || parts.setbacks[0].Pause != 24*time.Hour || !parts.setbacks[0].Excused {
			t.Errorf("setbacks %+v", parts.setbacks)
		}
	})
}

func TestALongItemTakesSeveralTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parts := newPassages(t, 500)
		parts.in.Model = "words/1"
		parts.answering = func(context.Context) { time.Sleep(110 * time.Second) }
		parts.work(t, time.Hour)
		if last := parts.steps[len(parts.steps)-1]; last != "finish embed" || len(parts.vectors) != 500 {
			t.Errorf("%d passages have a vector, the last step is %s", len(parts.vectors), last)
		}
		turn := knowledge.Setback{Failure: "k09.unavailable.deadline", Excused: true}
		if len(parts.calls) != 8 || !slices.Equal(parts.setbacks, slices.Repeat([]knowledge.Setback{turn}, 1)) {
			t.Errorf("after %d questions: %+v", len(parts.calls), parts.setbacks)
		}
	})
}

func TestVectorsOfAStateThatHasChanged(t *testing.T) {
	for name, wanted := range map[string]struct {
		change func(parts *standIns)
		rest   []string
	}{
		"deletion": {func(p *standIns) { p.object = nil }, vectored[6:8]},
		"new revision": {
			func(p *standIns) { p.object.Revision, p.passages = 4, p.passages[1:] },
			[]string{"hold a.txt", "keep p2 in 1"},
		},
		"other title": {func(p *standIns) { p.object.Described = wire.SHA256(nil) }, vectored[6:8]},
	} {
		synctest.Test(t, func(t *testing.T) {
			parts := newPassages(t, 2)
			parts.in.Model = "words/1"
			parts.answering = func(context.Context) { wanted.change(parts) }
			parts.work(t, time.Second)
			expected := slices.Concat(vectored[2:6], wanted.rest, vectored[10:])
			if !slices.Equal(parts.steps, expected) || parts.saved != nil {
				t.Errorf("%s: %q", name, parts.steps)
			}
		})
	}
}

func TestTheTextComesFromTheIndexAsItIsInForce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// A derivation with the new title is still to come, and orders the vectors anew.
		older := newPassages(t, 2)
		older.in.Model = "words/1"
		entry := older.entries["p1"]
		entry.Described.Title = "Before"
		older.entries["p1"] = entry
		older.work(t, time.Second)
		older.expect(t, "known p1 p2", "read entries p1 p2", "finish embed")
		for name, change := range map[string]func(parts *standIns){
			"another text": func(p *standIns) {
				entry := p.entries["p1"]
				entry.Passage.Text = "Somebody has changed this."
				p.entries["p1"] = entry
			},
			"no entry": func(p *standIns) { delete(p.entries, "p1") },
		} {
			parts := newPassages(t, 2)
			parts.in.Model = "words/1"
			change(parts)
			parts.work(t, time.Second)
			if len(parts.calls) != 0 || len(parts.setbacks) != 1 || parts.setbacks[0].Excused ||
				parts.setbacks[0].Failure != "k09.internal.bad_response" {
				t.Errorf("%s: %+v", name, parts.setbacks)
			}
		}
	})
}
