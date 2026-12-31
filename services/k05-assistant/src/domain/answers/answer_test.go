// Tests of what is left of an answer when an original is gone.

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
	if answer.Outcome != answers.Answered || answer.Question != before.Question {
		t.Errorf("at the end there is %+v", answer)
	}
	if got := left(before); !reflect.DeepEqual(got, whole) {
		t.Errorf("the answer before is another one now: %+v", got)
	}
}
