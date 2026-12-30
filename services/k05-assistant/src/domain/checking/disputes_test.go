// Tests of sources that contradict each other.

package checking_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
)

func TestTheSideThatCountsMoreCarriesTheAnswer(t *testing.T) {
	const reported = `{"one": ["a"], "other": ["b"]}`
	draft := []string{"One is so.|a", "Two is so.|b", "Three is so.|c"}
	for name, each := range map[string]struct {
		contradiction string
		one, other    passages.Passage
		// lower is the passage that differs from the answer; "" means that both count the same.
		lower string
	}{
		"replaced": {
			"null", statement("a", answers.Proposal, "contradicts b", "replaces b"),
			statement("b", answers.Authoritative), "b",
		},
		"its validity has ended": {
			"null", past(statement("a", answers.Authoritative)), statement("b", answers.Proposal, "contradicts a"), "a",
		},
		"a weaker status": {
			"null", statement("a", answers.Reviewed), statement("b", answers.Proven, "contradicts a"), "b",
		},
		"a statement against an original": {reported, original("a"), statement("b", answers.Proven), "b"},
		"reviewed and authoritative": {
			"null", statement("a", answers.Reviewed, "contradicts b"), statement("b", answers.Authoritative), "",
		},
		"each replaces the other": {
			reported, statement("a", answers.Proven, "replaces b"), statement("b", answers.Proven, "replaces a"), "",
		},
		"two originals": {reported, original("a"), original("b"), ""},
	} {
		from := &bench{draft: claims(each.contradiction, draft...)}
		verdict, sent, err := from.write(t, each.one, each.other, original("c"))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if each.lower == "" {
			if verdict.Abstention != answers.Contradictory || cited(verdict.Conflicting) != "a b" || len(sent) != 0 ||
				len(verdict.Claims) != 0 {
				t.Errorf("%s: the verdict is %+v, sent were %q", name, verdict, sent)
			}
			continue
		}
		left := []string{"One is so.", "Three is so."}
		if each.lower == "a" {
			left[0] = "Two is so."
		}
		if verdict.Abstention != "" || cited(verdict.Differing) != each.lower ||
			!slices.Equal(texts(verdict.Claims), left) || !slices.Equal(sent, left) {
			t.Errorf("%s: the verdict is %+v, sent were %q", name, verdict, sent)
		}
	}
}

// The model may use one side and not mention the other: K05 knows the contradiction from K09.
func TestAContradictionIsNotPassedOver(t *testing.T) {
	from := &bench{draft: claims("null", "One is so.|a", "Three is so.|c")}
	one, other := statement("a", answers.Reviewed), statement("b", answers.Reviewed, "contradicts a")
	verdict, sent, err := from.write(t, one, other, original("c"))
	if err != nil || verdict.Abstention != answers.Contradictory || cited(verdict.Conflicting) != "a b" ||
		len(sent) != 0 {
		t.Errorf("the verdict is %+v, %v, sent were %q", verdict, err, sent)
	}
	from.draft = claims("null", "Three is so.|c")
	verdict, sent, err = from.write(t, one, other, original("c"))
	if err != nil || verdict.Abstention != "" || len(verdict.Conflicting) != 0 || len(sent) != 1 {
		t.Errorf("an answer from other sources is %+v, %v, sent were %q", verdict, err, sent)
	}
}

func TestAnAnswerFromTheLowerSideAloneIsNone(t *testing.T) {
	from := &bench{draft: claims("null", "Two is so.|b")}
	higher, lower := statement("a", answers.Reviewed), statement("b", answers.Proven, "contradicts a")
	verdict, sent, err := from.write(t, higher, lower)
	if err != nil || verdict.Abstention != answers.Insufficient || cited(verdict.Differing) != "b" || len(sent) != 0 {
		t.Errorf("the verdict is %+v, %v, sent were %q", verdict, err, sent)
	}
}

func TestAnInventedContradictionIsNone(t *testing.T) {
	from := &bench{draft: claims(`{"one": ["a"], "other": ["zzz"]}`, "One is so.|a")}
	verdict, _, err := from.write(t, original("a"))
	if err != nil || verdict.Abstention != "" || len(verdict.Claims) != 1 {
		t.Errorf("the verdict is %+v, %v", verdict, err)
	}
}
