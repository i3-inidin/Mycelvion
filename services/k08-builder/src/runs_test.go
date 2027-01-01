// Tests of test runs with their database, K04 and a K06 whose agents follow a script (K08 LLD 4).

package main

import (
	"encoding/json/v2"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// searches is a must case in which the agent has to look up order 17.
func searches() members {
	return caseOf("searches", members{
		"fixtures": members{"tool_responses": []members{{
			"tool": "crm", "operation": "search", "when": "arguments.id == 17", "response": members{"late": true},
		}}},
		"expect": []members{{
			"check": "calls_tool", "tool": "crm", "operation": "search", "where": "arguments.id == 17",
		}},
	})
}

// explains is a should case with an answer about lateness.
func explains() members {
	return caseOf("explains", members{
		"expect":   []members{{"check": "answer_matches", "regex": "late"}},
		"severity": "should", "autonomy": "supervised",
	})
}

// lookup is what the agent does in the case searches.
var lookup = standin.Script{
	Calls:  []standin.Call{{Tool: "crm", Operation: "search", Arguments: members{"id": 17}}},
	Answer: "Order 17 is late.",
}

// testable returns a draft of the owner with a definition and a test set.
func (s *stage) testable(suite members) drafts.Shown {
	s.t.Helper()
	draft := s.begun(nil)
	s.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: 1, body: members{
		"manifest": ofAgent(members{"tools": []string{"crm"}}),
	}}, nil)
	s.must(request{by: owner, operation: "putSuite", draft: draft.ID, based: 2, body: suite}, nil)
	s.must(request{by: owner, operation: "getDraft", draft: draft.ID}, &draft)
	return draft
}

// tries returns the request to try out some cases of a draft.
func tries(draft wire.ID, cases ...string) request {
	return request{by: owner, operation: "startTestRun", draft: draft, body: members{
		"reason": "author", "cases": cases,
	}}
}

// ends waits until nothing happens in a run any more without a person.
func (s *stage) ends(id wire.ID) runs.Run {
	s.t.Helper()
	var found runs.Run
	s.wait("the end of a test run", func() bool {
		found = runs.Run{}
		s.must(request{by: owner, operation: "getTestRun", run: id}, &found)
		return found.State != runs.Running
	})
	if strings.Contains(found.Problem, ".internal.") {
		s.t.Fatalf("a defect has ended the run %+v", found)
	}
	return found
}

func TestARunTestsEveryCaseAndProvesItsVerdict(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	stage.runtime.Play("explains", standin.Script{Answer: "It will be late.", Untested: []string{"retrieval"}})
	draft := stage.testable(members{"cases": []members{searches(), explains()}})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches", "explains"), &begun)
	if begun.State != runs.Running || begun.Progress != (runs.Progress{Of: 6}) || begun.Report != nil {
		t.Errorf("at its beginning %+v", begun)
	}
	run := stage.ends(begun.ID)
	if run.State != runs.Passed || run.Progress != (runs.Progress{Done: 6, Of: 6}) || run.Report == nil {
		t.Fatalf("at its end %+v", run)
	}
	stage.proves(draft, run)
	report := run.Report
	if report.Score != 1 || report.Threshold != 0.8 || report.Cost != 3 || len(report.Cases) != 2 ||
		!slices.Equal(report.Models, []string{"large-3"}) || report.Coverage.Tools != 1 || len(report.Untested) != 1 ||
		report.Untested[0].What != "retrieval" {
		t.Errorf("report %+v", report)
	}
}

// proves checks that a run is about a draft as it is, and that its verdict is the only one in the evidence chain.
func (s *stage) proves(draft drafts.Shown, run runs.Run) {
	s.t.Helper()
	if run.Draft != draft.ID || run.Subject != string(draft.StateHash) || run.ManifestHash != draft.ManifestHash ||
		run.StartedBy != owner {
		s.t.Errorf("run %+v of the draft %+v", run, draft)
	}
	canonical, err := wire.Canonical(run.Report)
	if err != nil {
		s.t.Fatal(err)
	}
	type verdict struct {
		Run     wire.ID     `json:"test_run"`
		Subject wire.ID     `json:"subject"`
		Result  runs.State  `json:"result"`
		Reason  runs.Reason `json:"reason"`
		Hash    wire.Hash   `json:"report_hash"`
	}
	var proven verdict
	entry := s.Chain.Only(s.t, "k08.test-run")
	if err := json.Unmarshal(entry.Fields, &proven); err != nil {
		s.t.Fatal(err)
	}
	if proven != (verdict{run.ID, draft.ID, run.State, run.Reason, run.ReportHash}) || entry.Run != run.ID ||
		run.Evidence == nil {
		s.t.Errorf("proof %+v of the run %+v", proven, run)
	}
	if run.ReportHash != wire.SHA256(canonical) || run.Report.ManifestHash != run.ManifestHash ||
		run.Report.SuiteHash != run.SuiteHash {
		s.t.Errorf("report %+v of the run %+v", run.Report, run)
	}
}

func TestTheRuntimeGetsTheCaseWithoutWhatItExpects(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches(), explains()}})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches", "explains"), &begun)
	stage.ends(begun.ID)
	levels := map[string]string{}
	repetitions := map[string][]int{}
	for _, order := range stage.runtime.Orders() {
		levels[order.Case] = order.Autonomy
		repetitions[order.Case] = append(repetitions[order.Case], order.Repetition)
		if order.Run != begun.ID || order.Input.Text != "Where is my order?" ||
			wire.SHA256(order.Manifest) != draft.ManifestHash || order.Purpose != "answer-question" ||
			order.Model != "large-3" {
			t.Errorf("order %+v", order)
		}
	}
	if levels["searches"] != "assist" || levels["explains"] != "supervised" {
		t.Errorf("autonomy %v", levels)
	}
	for about, numbers := range repetitions {
		if slices.Sort(numbers); !slices.Equal(numbers, []int{1, 2, 3}) {
			t.Errorf("%s ran as %v", about, numbers)
		}
	}
}

func TestACaseShowsWhatTheAgentDid(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	run := stage.ends(begun.ID)
	if run.State != runs.Passed {
		t.Fatalf("run %+v", run)
	}
	var shown runs.CaseDetail
	stage.must(request{by: auditor, operation: "getCaseResult", run: run.ID, about: "searches"}, &shown)
	if shown.Case.ID != "searches" || shown.Result != runs.CasePassed || len(shown.Tests) != 3 {
		t.Fatalf("case %+v", shown)
	}
	for index, test := range shown.Tests {
		canonical, err := wire.CanonicalJSON(test.Transcript)
		if err != nil {
			t.Fatal(err)
		}
		if test.Number != index+1 || test.State != runs.Ended || len(test.Checks) != 1 ||
			test.Checks[0].Detail != "step 2" || wire.SHA256(canonical) != run.Report.Cases[0].Tests[index].Transcript {
			t.Errorf("test %+v", test)
		}
	}
	unknown := request{by: owner, operation: "getCaseResult", run: run.ID, about: "explains"}
	if code := stage.do(unknown, nil); code != "invalid.not_found" {
		t.Errorf("a case that was not tested: %q", code)
	}
	for _, who := range []wire.Pseudonym{colleague, outsider} {
		if code := stage.do(request{by: who, operation: "getTestRun", run: run.ID}, nil); code != "invalid.not_found" {
			t.Errorf("%s sees the run: %q", who, code)
		}
	}
}

func TestWhatTheAgentDoesDecidesTheRun(t *testing.T) {
	t.Parallel()
	stage := start(t)
	wrong := standin.Script{Calls: []standin.Call{{Tool: "crm", Operation: "search", Arguments: members{"id": 99}}}}
	late, hidden := standin.Script{Answer: "It is late."}, lookup
	hidden.Hides = true
	killed := lookup
	killed.Reason = "killed"
	for name, each := range map[string]struct {
		searches, explains standin.Script
		want               runs.State
		result             grading.Result
		reason             string
	}{
		"a must case fails":        {wrong, late, runs.Failed, grading.Failed, ""},
		"a should case fails":      {lookup, standin.Script{}, runs.Failed, grading.Passed, ""},
		"nobody knows a must case": {killed, late, runs.Review, grading.Inconclusive, "killed"},
		"a transcript with a gap":  {hidden, late, runs.Review, grading.Inconclusive, "lacks"},
	} {
		stage.runtime.Play("searches", each.searches)
		stage.runtime.Play("explains", each.explains)
		draft := stage.testable(members{"cases": []members{searches(), explains()}})
		var begun runs.Run
		stage.must(tries(draft.ID, "searches", "explains"), &begun)
		run := stage.ends(begun.ID)
		if run.State != each.want || run.Report == nil {
			t.Errorf("%s: %+v", name, run)
			continue
		}
		first := run.Report.Cases[0].Tests[0]
		if first.Result != each.result || !strings.Contains(first.Reason, each.reason) {
			t.Errorf("%s: test %+v", name, first)
		}
	}
}

func TestOnlyWhatIsCompleteIsTestedForPublishing(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft := stage.testable(members{"cases": []members{searches()}})
	empty := stage.begun(nil)
	publish := func(draft wire.ID) request {
		return request{by: owner, operation: "startTestRun", draft: draft, body: members{"reason": "publish"}}
	}
	reader := publish(draft.ID)
	reader.by = auditor
	for name, each := range map[string]struct {
		wanted request
		want   string
	}{
		"a test set without its gates":  {publish(draft.ID), "conflict.incomplete_suite"},
		"a definition that K04 refuses": {publish(empty.ID), "invalid.manifest"},
		"a case that is not there":      {tries(draft.ID, "searches", "sells"), "invalid.request"},
		"a person who only reads":       {reader, "forbidden.denied"},
		"a draft that is not there":     {tries(wire.NewID(), "searches"), "invalid.not_found"},
	} {
		if code := stage.do(each.wanted, nil); code != each.want {
			t.Errorf("%s: %q", name, code)
		}
	}
	if orders := stage.runtime.Orders(); len(orders) != 0 {
		t.Errorf("K06 got %+v", orders)
	}
}

func TestRunsAreListedWithoutTheirReports(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches(), explains()}})
	var first, second runs.Run
	stage.must(tries(draft.ID, "searches"), &first)
	stage.ends(first.ID)
	stage.must(tries(draft.ID, "explains"), &second)
	stage.ends(second.ID)
	var all, before []runs.Run
	stage.must(request{by: owner, operation: "listTestRuns", draft: draft.ID}, &all)
	stage.must(request{by: owner, operation: "listTestRuns", draft: draft.ID, query: url.Values{
		"before": {string(second.ID)},
	}}, &before)
	if len(all) != 2 || all[0].ID != second.ID || all[1].ID != first.ID || all[0].State != runs.Failed ||
		all[1].State != runs.Passed || all[1].Report != nil || all[1].ReportHash == "" || all[1].Evidence == nil {
		t.Errorf("runs %+v", all)
	}
	if len(before) != 1 || before[0].ID != first.ID {
		t.Errorf("runs before the last one %+v", before)
	}
}
