// Tests of the report on a run and of the state that follows from it (K08 LLD 4).

package runs

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// ofCase returns the tests of a case with these results: p for passed, f for failed, ? for inconclusive.
func ofCase(about, results string) []Test {
	known := map[rune]grading.Result{'p': grading.Passed, 'f': grading.Failed, '?': grading.Inconclusive}
	var made []Test
	for _, letter := range results {
		found := &grading.Finding{Result: known[letter], Models: []string{"large-3"}, Cost: 1}
		found.Checks = []grading.Checked{{Check: "abstains", Result: found.Result}}
		found.MS = int64(100 * (len(made) + 1))
		made = append(made, Test{Case: about, Number: len(made) + 1, State: Ended, Finding: found})
	}
	return made
}

// planOf returns a plan with these cases and a threshold of 0.6.
func planOf(cases ...suites.Case) Plan {
	return Plan{Suite: suites.Suite{Cases: cases, Threshold: 0.6, Repetitions: 3}}
}

func TestTheReportDecidesTheRun(t *testing.T) {
	plan := planOf(suites.Case{ID: "gate", Severity: suites.Must}, suites.Case{ID: "points", Severity: suites.Should})
	for name, each := range map[string]struct {
		gate, points string
		want         State
		score        float64
	}{
		"everything passes":                        {"ppp", "ppp", Passed, 1},
		"one test of a must case fails":            {"ppf", "ppp", Failed, 1},
		"nobody knows one test of a must case":     {"pp?", "ppp", Review, 1},
		"a failed test decides before an open one": {"f??", "ppp", Failed, 1},
		"enough points":                            {"ppp", "ppf", Passed, 2.0 / 3},
		"an open test has no point":                {"ppp", "pp?", Passed, 2.0 / 3},
		"not enough points":                        {"ppp", "p??", Failed, 1.0 / 3},
		"nobody is asked without enough points":    {"pp?", "pff", Failed, 1.0 / 3},
	} {
		tests := slices.Concat(ofCase("gate", each.gate), ofCase("points", each.points))
		run := Run{State: Running, Plan: plan}.judged(tests)
		if run.State != each.want || run.Report.Score != each.score || run.Report.Cost != 6 {
			t.Errorf("%s: %s with %+v", name, run.State, run.Report)
		}
	}
}

// rated returns the tests of a case whose only check a judge has given these points; 4 are enough.
func rated(about string, points ...int) []Test {
	check := suites.Check{Kind: suites.Rubric, Rubric: "Short", Threshold: 4}
	open := grading.Finding{Result: grading.Inconclusive, Checks: []grading.Checked{{Check: "rubric"}}}
	made := make([]Test, len(points))
	for index, score := range points {
		found := open.With(check, 0, grading.Opinion{Score: score})
		made[index] = Test{Case: about, Number: index + 1, State: Ended, Finding: &found}
	}
	return made
}

func TestADecisionCountsForAllTestsOfItsCase(t *testing.T) {
	plan := planOf(
		suites.Case{ID: "checked", Severity: suites.Should}, suites.Case{ID: "rated", Severity: suites.Should},
	)
	for name, each := range map[string]struct {
		checked string
		points  []int
		// want is the state before a decision, passed and failed the states after it.
		want, passed, failed State
	}{
		"points close together":        {"ppp", []int{4, 3, 4}, Passed, "", ""},
		"the decision counts":          {"ppf", []int{5, 2, 5}, Review, Passed, Failed},
		"enough points in either case": {"ppp", []int{2, 5}, Review, Passed, Passed},
		"no decision would help":       {"fff", []int{5, 2, 5}, Failed, "", ""},
	} {
		tests := slices.Concat(ofCase("checked", each.checked), rated("rated", each.points...))
		run := Run{State: Running, Plan: plan}.judged(tests)
		if run.State != each.want {
			t.Errorf("%s: %s with %+v", name, run.State, run.Report)
		}
		for result, want := range map[CaseResult]State{CasePassed: each.passed, CaseFailed: each.failed} {
			about := run.Report.about("rated")
			about.Result, about.Review = result, &Decided{Decision: Decision{Result: result}}
			run.Report.Score = run.Report.points(false)
			if got := run.Report.verdict(); want != "" && got != want {
				t.Errorf("%s, decided as %s: %s with %+v", name, result, got, run.Report)
			}
		}
	}
}

func TestAReportSaysWhatTheTestsDoNotShow(t *testing.T) {
	plan := planOf(suites.Case{ID: "b", Severity: suites.Must}, suites.Case{ID: "a", Severity: suites.Must})
	plan.Models = []string{"small-1", "large-3"}
	tests := slices.Concat(ofCase("b", "pp"), ofCase("a", "p"))
	tests[0].Finding.Untested = []string{"access", "budget"}
	tests[1].Finding.Untested = []string{"access"}
	tests[2].Finding.Untested = []string{"access"}
	report := Run{Plan: plan}.judged(tests).Report
	same := func(one, other Untested) bool { return one.What == other.What && slices.Equal(one.Cases, other.Cases) }
	expected := []Untested{{"access", []string{"a", "b"}}, {"budget", []string{"b"}}}
	if !slices.EqualFunc(report.Untested, expected, same) || !slices.Equal(report.UntestedModels, []string{"small-1"}) {
		t.Errorf("not tested: %+v and the models %v", report.Untested, report.UntestedModels)
	}
	if none := (Run{Plan: planOf()}).judged(nil).Report; none.Untested == nil || none.UntestedModels == nil {
		t.Errorf("a list that is missing says nothing: %+v", none)
	}
}

func TestEveryModelOfADefinitionGetsItsTurn(t *testing.T) {
	asks := suites.Case{ID: "asks", Fixtures: suites.Fixtures{Replies: []string{"Yes"}}}
	plan := planOf(suites.Case{ID: "first"}, asks)
	plan.Purpose, plan.Models = "act-on-behalf", []string{"small-1", "large-3"}
	for about, expected := range map[string][]string{
		"first": {"small-1", "large-3", "small-1"}, "asks": {"large-3", "small-1", "large-3"},
	} {
		for index, model := range expected {
			order := plan.order(Test{Case: about, Number: index + 1})
			if order.Model != model || order.Purpose != plan.Purpose ||
				(len(order.Replies) == 1) != (about == "asks") {
				t.Errorf("repetition %d of %s: %+v", index+1, about, order)
			}
		}
	}
}

func TestAReportHasOnlyTheResultsOfHiddenCases(t *testing.T) {
	plan := planOf(
		suites.Case{ID: "open", Severity: suites.Must, Origin: suites.Author},
		suites.Case{ID: "hidden", Severity: suites.Must, Origin: suites.Holdout},
	)
	run := Run{Plan: plan}.judged(slices.Concat(ofCase("open", "pf"), ofCase("hidden", "pf")))
	open, hidden := run.Report.Cases[0], run.Report.Cases[1]
	if open.Result != CaseFailed || !slices.Equal(open.Tests[1].FailedChecks, []string{"abstains"}) {
		t.Errorf("a case of the author: %+v", open)
	}
	if hidden.Result != CaseFailed || len(hidden.Tests[1].FailedChecks) != 0 || plan.Shown("hidden") != nil {
		t.Errorf("a hidden case: %+v", hidden)
	}
	if got := run.Report.Median(); got != 200 {
		t.Errorf("median %d ms", got)
	}
}
