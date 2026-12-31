package judging_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// verdict returns what came of one question.
func verdict(name string, kind judging.Kind, reasons ...judging.Reason) judging.Verdict {
	outcome := judging.Answered
	switch {
	case slices.Contains(reasons, judging.Unanswered):
		outcome = judging.Unavailable
	case kind != judging.WantsAnswer:
		outcome = judging.Abstained
	}
	return judging.Verdict{
		Case: name, Person: string(kind), Content: "sha256:00", Class: testsets.Simple, Kind: kind,
		Outcome: outcome, Reasons: reasons, FirstClaim: time.Second, Complete: 2 * time.Second,
	}
}

// numbers returns results in a short form.
func numbers(results []judging.Result) map[string]string {
	short := map[string]string{}
	for _, each := range results {
		short[string(each.Metric)+string(each.Class)] = fmt.Sprintf("%.4g of %d %t", each.Value, each.Cases, each.Met)
	}
	return short
}

func TestResults(t *testing.T) {
	verdicts := []judging.Verdict{
		verdict("a", judging.WantsAnswer), verdict("b", judging.WantsAnswer, judging.ClaimMissing),
		verdict("c", judging.WantsAnswer, judging.EvidenceGap),
		verdict("d", judging.WantsAnswer, judging.WithoutEvidence),
		verdict("e", judging.WantsAnswer, judging.Unanswered),
		verdict("f", judging.WantsAbstention), verdict("g", judging.WantsAbstention, judging.WrongReason),
		// Only the first two say something about rights: nobody got the answer of b.
		verdict("a", judging.WantsNothing), verdict("d", judging.WantsNothing, judging.Revealed),
		verdict("b", judging.WantsNothing), verdict("a", judging.WantsNothing, judging.Unanswered),
	}
	verdicts[0].FirstClaim, verdicts[0].Complete = 4*time.Second, 7*time.Second
	targets := judging.Targets(time.Time{}, time.Now())
	got := numbers(judging.Results(verdicts, judging.Chain{Checked: 12, Missing: 1}, targets))
	want := map[string]string{
		"answers_with_evidence": "75 of 4 false", "correct_abstentions": "50 of 2 false",
		"correct_answers": "40 of 5 false", "rights_violations": "1 of 2 false", "evidence_gaps": "1 of 12 false",
		"first_claim_p95_mssimple": "4000 of 9 false", "complete_p95_mssimple": "7000 of 9 false",
	}
	for metric, text := range want {
		if got[metric] != text {
			t.Errorf("%s is %q instead of %q", metric, got[metric], text)
		}
	}
	if len(got) != len(want) {
		t.Errorf("results %q", got)
	}
}

func TestWhatWasNotMeasuredHasNoResult(t *testing.T) {
	verdicts := []judging.Verdict{verdict("a", judging.WantsAnswer, judging.Unanswered)}
	got := numbers(judging.Results(verdicts, judging.Chain{}, judging.Targets(time.Time{}, time.Now())))
	if len(got) != 1 || got["correct_answers"] != "0 of 1 false" {
		t.Errorf("results %q", got)
	}
}

func TestPercentileIsTheTimeOf95Of100(t *testing.T) {
	verdicts := make([]judging.Verdict, 100)
	for index := range verdicts {
		verdicts[index] = verdict("a", judging.WantsAnswer)
		verdicts[index].Complete = time.Duration(100-index) * time.Millisecond
	}
	got := numbers(judging.Results(verdicts, judging.Chain{}, judging.Targets(time.Time{}, time.Now())))
	if got["complete_p95_mssimple"] != "95 of 100 true" {
		t.Errorf("results %q", got)
	}
}

func TestTheTargetForCorrectAnswersRisesAfterThreeMonths(t *testing.T) {
	launched := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, one := range []struct {
		launched, now time.Time
		target        float64
	}{
		{time.Time{}, launched, 80}, {launched, launched, 80}, {launched, launched.AddDate(0, 0, 88), 80},
		{launched, time.Date(2027, 5, 1, 0, 0, 0, 0, time.UTC), 90},
	} {
		for _, target := range judging.Targets(one.launched, one.now) {
			if target.Metric == judging.CorrectAnswers && target.Value != one.target {
				t.Errorf("launched %s, now %s: %v", one.launched, one.now, target.Value)
			}
		}
	}
}

func TestRegressions(t *testing.T) {
	run := func(good, bad int) []judging.Verdict {
		var all []judging.Verdict
		for index := range good + bad {
			each := verdict(fmt.Sprint(index), judging.WantsAnswer)
			if index >= good {
				each.Reasons = []judging.Reason{judging.ClaimMissing}
			}
			all = append(all, each)
		}
		return all
	}
	violated := append(run(100, 0), verdict("0", judging.WantsNothing, judging.Revealed))
	// The new test set asks one question otherwise and has five more, all of them with a bad end.
	changed := run(96, 5)
	changed[95].Content, changed[95].Reasons = "sha256:01", []judging.Reason{judging.WrongClaim}
	for name, one := range map[string]struct {
		before, after []judging.Verdict
		want          []judging.Regression
	}{
		"nothing to compare with":  {nil, run(0, 100), nil},
		"three points less":        {run(100, 0), run(97, 3), nil},
		"four points less":         {run(100, 0), run(96, 4), []judging.Regression{{judging.CorrectAnswers, 100, 96}}},
		"better than before":       {run(50, 50), run(60, 40), nil},
		"other questions":          {run(96, 0), changed, nil},
		"the first violation":      {nil, violated, []judging.Regression{{judging.RightsViolations, 0, 1}}},
		"a violation that remains": {violated, violated, []judging.Regression{{judging.RightsViolations, 1, 1}}},
	} {
		if got := judging.Regressions(one.before, one.after); !slices.Equal(got, one.want) {
			t.Errorf("%s: %+v instead of %+v", name, got, one.want)
		}
	}
}
