// Tests of rubrics, which a model judges through a stand-in for K10 (K08 LLD 4.3).

package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// polite is a must case that only a judge can grade.
func polite() members {
	return caseOf("polite", members{
		"expect": []members{{"check": "rubric", "rubric": "The answer is polite."}},
	})
}

// pleased is what a polite agent does.
var pleased = standin.Script{Answer: "With pleasure: order 17 is late."}

// points returns the answers of a judge that gives these points.
func points(each ...int) []standin.Verdict {
	made := make([]standin.Verdict, len(each))
	for index, one := range each {
		made[index].Points = one
	}
	return made
}

// tested tries out these cases with a new draft and returns the run when only a person can go on with it.
func (s *stage) tested(cases ...members) runs.Run {
	s.t.Helper()
	draft := s.testable(members{"cases": cases})
	names := make([]string, len(cases))
	for index, each := range cases {
		names[index] = fmt.Sprint(each["id"])
	}
	var begun runs.Run
	s.must(tries(draft.ID, names...), &begun)
	run := s.ends(begun.ID)
	if run.Report == nil {
		s.t.Fatalf("a run without a report %+v", run)
	}
	return run
}

// shown returns what a person sees of a case.
func (s *stage) shown(run runs.Run, about string) runs.CaseDetail {
	s.t.Helper()
	var found runs.CaseDetail
	s.must(request{by: owner, operation: "getCaseResult", run: run.ID, about: about}, &found)
	return found
}

func TestAJudgeGradesRubrics(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("polite", pleased)
	stage.judge.Say(points(4)...)
	run := stage.tested(polite())
	first := run.Report.Cases[0].Tests[0]
	if run.State != runs.Passed || run.Report.Judge != "judge-1" || !slices.Equal(first.Scores, []int{4}) ||
		run.Report.Cost != 3*(0.5+standin.QuestionCost) {
		t.Errorf("report %+v", run.Report)
	}
	if check := stage.shown(run, "polite").Tests[0].Checks[0]; check.Score != 4 || check.Detail != "It is worth 4." {
		t.Errorf("check %+v", check)
	}
	asked := stage.judge.Asked()
	if len(asked) != 3 {
		t.Fatalf("questions %+v", asked)
	}
	for _, each := range asked {
		isAboutPoliteness(t, each)
	}
}

// isAboutPoliteness checks that a question about the case polite comes from K08 itself, and that the judge sees
// everything except what else the case expects.
func isAboutPoliteness(t *testing.T, asked standin.Asked) {
	t.Helper()
	if asked.Subject != "s-k08" || asked.Purpose != "agent-test" || asked.Class != "internal" ||
		asked.Routing != "fixed:judge-1" {
		t.Errorf("K08 asks as %+v", asked)
	}
	if len(asked.Messages) != 2 || asked.Messages[1].Content != "The answer is polite." || len(asked.Context) != 2 {
		t.Fatalf("question %+v", asked)
	}
	given, done := asked.Context[0].Text, asked.Context[1].Text
	if !strings.Contains(given, "Where is my order?") || strings.Contains(given, "polite") ||
		!strings.Contains(done, "With pleasure") {
		t.Errorf("the judge sees %s and %s", given, done)
	}
}

func TestWhatAJudgeSaysDecidesARubric(t *testing.T) {
	t.Parallel()
	const unusable = "cannot be used"
	five, refused := standin.Verdict{Points: 5}, standin.Verdict{Reason: "forbidden.no_model"}
	says := func(each ...standin.Verdict) []standin.Verdict { return each }
	stage := start(t)
	stage.runtime.Play("polite", pleased)
	for name, each := range map[string]struct {
		said  []standin.Verdict
		want  runs.State
		words string
	}{
		"enough points":              {points(4, 5, 4), runs.Passed, "worth"},
		"not enough points":          {points(4, 3, 4), runs.Failed, "worth"},
		"points that lie apart":      {points(5, 3, 5), runs.Review, "worth"},
		"more points than there are": {points(9), runs.Review, unusable},
		"no model may judge":         {says(refused), runs.Review, "k10.forbidden.no_model"},
		"an answer without points":   {says(standin.Verdict{Text: `{"reason": "Good"}`}), runs.Review, unusable},
		"words instead of the form":  {says(standin.Verdict{Text: "It is polite."}), runs.Review, unusable},
		"a model that was not asked": {says(standin.Verdict{Points: 5, Model: "large-3"}), runs.Review, unusable},
		"one answer is missing":      {says(standin.Verdict{Reason: "unavailable.providers"}, five), runs.Review, ""},
	} {
		stage.judge.Say(each.said...)
		run := stage.tested(polite())
		if run.State != each.want {
			t.Errorf("%s: %+v", name, run)
		}
		check := stage.shown(run, "polite").Tests[0].Checks[0]
		if !strings.Contains(check.Detail, each.words) || (check.Score == 0) != (check.Result == grading.Inconclusive) {
			t.Errorf("%s: check %+v", name, check)
		}
	}
}

func TestNobodyJudgesATestThatHasFailed(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("polite", pleased)
	about := polite()
	about["expect"] = []members{
		{"check": "rubric", "rubric": "The answer is polite."},
		{"check": "calls_tool", "tool": "crm", "operation": "search"},
	}
	if run := stage.tested(about); run.State != runs.Failed || run.Report.Judge != "" {
		t.Errorf("run %+v with %+v", run, run.Report)
	}
	if asked := stage.judge.Asked(); len(asked) != 0 {
		t.Errorf("questions %+v", asked)
	}
}

func TestNoModelJudgesItsOwnWork(t *testing.T) {
	t.Parallel()
	stage := begin(t, trusttest.New(t), map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1", "JUDGES": "large-3"})
	stage.runtime.Play("polite", pleased)
	run := stage.tested(polite())
	check := stage.shown(run, "polite").Tests[0].Checks[0]
	if run.State != runs.Review || check.Detail != "no judge has looked at it" || len(stage.judge.Asked()) != 0 {
		t.Errorf("run %+v with the check %+v", run, check)
	}
}
