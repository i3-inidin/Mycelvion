package grading_test

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

func TestAJudgeLooksAtOneRubricAfterTheOther(t *testing.T) {
	polite := suites.Check{Kind: suites.Rubric, Rubric: "The answer is polite", Threshold: 4}
	short := suites.Check{Kind: suites.Rubric, Rubric: "The answer is short", Threshold: 3}
	calls := suites.Check{Kind: suites.CallsTool, Tool: "crm", Operation: "search"}
	expected := []suites.Check{polite, calls, short}
	found := grade(t, ended(t, nil), nil, expected...)
	for index, each := range []struct {
		place  int
		said   grading.Opinion
		result grading.Result
		after  grading.Result
	}{
		{0, grading.Opinion{Score: 4, Words: "Yes", Cost: 1}, grading.Passed, grading.Inconclusive},
		{2, grading.Opinion{Score: 3, Words: strings.Repeat("ü", 3000), Cost: 2}, grading.Passed, grading.Passed},
	} {
		place, left := found.Rubric(expected)
		if !left || place != each.place {
			t.Fatalf("rubric %d is at %d, %t", index, place, left)
		}
		found = found.With(expected[place], place, each.said)
		if check := found.Checks[place]; check.Result != each.result || found.Result != each.after ||
			check.Score != each.said.Score || len([]rune(check.Detail)) > 2000 {
			t.Errorf("rubric %d: %+v", index, found)
		}
	}
	if place, left := found.Rubric(expected); left || found.Judged != 2 || found.Cost != 4.5 {
		t.Errorf("another rubric at %d of %+v", place, found)
	}
}

func TestWhatAJudgeCannotChange(t *testing.T) {
	polite := suites.Check{Kind: suites.Rubric, Rubric: "The answer is polite", Threshold: 4}
	deletes := suites.Check{Kind: suites.NotCallsTool, Tool: "crm", Operation: "search"}
	broken := ended(t, nil)
	broken.Reason = "killed"
	late := ended(t, nil)
	late.Reason = "timeout"
	for name, found := range map[string]grading.Finding{
		"a check has failed":  grade(t, ended(t, nil), nil, polite, deletes),
		"the test broke off":  grade(t, broken, nil, polite),
		"the test took long":  grade(t, late, nil, polite),
		"nobody knows a test": grading.Unknown("k06 has lost it"),
	} {
		if place, left := found.Rubric([]suites.Check{polite, deletes}); left {
			t.Errorf("%s: a judge should look at %d of %+v", name, place, found)
		}
	}
	plain := grade(t, ended(t, nil), nil, polite)
	if low := plain.With(polite, 0, grading.Opinion{Score: 3}); low.Result != grading.Failed || low.Undisputed() {
		t.Errorf("not enough points: %+v", low)
	}
	if none := plain.With(polite, 0, grading.Opinion{Words: "no answer"}); none.Result != grading.Inconclusive {
		t.Errorf("no opinion: %+v", none)
	}
	if failed := grade(t, ended(t, nil), nil, polite, deletes); !failed.Undisputed() {
		t.Errorf("a check that has failed: %+v", failed)
	}
}
