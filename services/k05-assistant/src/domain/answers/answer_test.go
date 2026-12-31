// Tests of what is left of an answer when an original is gone, or when nobody knows it.

package answers_test

import (
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// claim returns a claim that rests on originals.
func claim(text string, status answers.Status, originals ...wire.ID) answers.Claim {
	return answers.Claim{Text: text, Status: status, Citations: cited(originals...)}
}

// cited returns a citation of each original.
func cited(originals ...wire.ID) []answers.Citation {
	var found []answers.Citation
	for _, each := range originals {
		found = append(found, answers.Citation{Original: each})
	}
	return found
}

// rest is what is left of an answer.
type rest struct {
	claims, removed int
	status          answers.Status
	originals       []wire.ID
}

func left(answer answers.Answer) rest {
	return rest{len(answer.Claims), answer.RemovedClaims, answer.Status, answer.Originals()}
}

func TestNothingIsLeftOfWhatRestsOnADeletedOriginal(t *testing.T) {
	before := answers.Answer{
		Question: "How do I travel?", Outcome: answers.Answered, Status: answers.Proposal, RemovedClaims: 1,
		Claims: []answers.Claim{
			claim("By train.", answers.Authoritative, "one"),
			claim("Or by bus.", answers.Proposal, "two", "one"),
			claim("Never by plane.", answers.Reviewed, "three"),
		},
		Conflicting: cited("one", "three"), Differing: cited("two", "one"),
	}
	whole, answer := rest{3, 1, answers.Proposal, []wire.ID{"one", "two", "three"}}, before
	for _, step := range []struct {
		gone    wire.ID
		removed int
		want    rest
	}{
		{"four", 0, whole},
		{"two", 1, rest{2, 2, answers.Reviewed, []wire.ID{"one", "three"}}},
		{"one", 1, rest{1, 3, answers.Reviewed, []wire.ID{"three"}}},
		{"three", 1, rest{0, 4, "", nil}},
	} {
		after, removed := answer.Without(step.gone)
		if got := left(after); removed != step.removed || !reflect.DeepEqual(got, step.want) {
			t.Errorf("without %s %d claims go, and there is %+v", step.gone, removed, got)
		}
		answer = after
	}
	if answer.RemovedContradictions != 4 {
		t.Errorf("%d contradictions went", answer.RemovedContradictions)
	}
	if answer.Outcome != answers.Answered || answer.Question != before.Question {
		t.Errorf("at the end there is %+v", answer)
	}
	if got := left(before); !reflect.DeepEqual(got, whole) {
		t.Errorf("the answer before is another one now: %+v", got)
	}
}

func TestWhatK09DoesNotKnowIsHeldBack(t *testing.T) {
	stored := answers.Answer{
		Outcome: answers.Answered, Status: answers.Proposal, RemovedClaims: 1,
		Claims: []answers.Claim{
			claim("By train.", answers.Authoritative, "one"),
			claim("Or by bus.", answers.Proposal, "two", "one"),
		},
		Conflicting: cited("two"), Differing: cited("two", "one"),
	}
	if all := stored.Withhold(nil); !reflect.DeepEqual(all, stored) {
		t.Errorf("with everything known there is %+v", all)
	}
	some := stored.Withhold([]wire.ID{"two", "three"})
	want := rest{1, 1, answers.Authoritative, []wire.ID{"one"}}
	if got := left(some); some.WithheldClaims != 1 || !reflect.DeepEqual(got, want) {
		t.Errorf("without one source %d claims are held back, and there is %+v", some.WithheldClaims, got)
	}
	// A claim counts once, also when K09 knows none of its sources.
	none := stored.Withhold([]wire.ID{"one", "two"})
	if some.WithheldContradictions != 2 || none.WithheldContradictions != 3 || none.RemovedContradictions != 0 {
		t.Errorf("%d and %d contradictions are held back", some.WithheldContradictions, none.WithheldContradictions)
	}
	if got := left(none); none.WithheldClaims != 2 || !reflect.DeepEqual(got, rest{0, 1, "", nil}) {
		t.Errorf("without both %d claims are held back, and there is %+v", none.WithheldClaims, got)
	}
}
