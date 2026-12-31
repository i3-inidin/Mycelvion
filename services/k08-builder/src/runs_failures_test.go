// Tests of test runs that somebody stops, or whose neighbours do not answer: no run ends with a verdict that
// nobody can prove (K08 LLD 4.1).

package main

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// held begins a run of the case searches whose agents wait until the function is called.
func (s *stage) held() (draft drafts.Shown, begun runs.Run, release func()) {
	s.t.Helper()
	wait := make(chan struct{})
	script := lookup
	script.Wait = wait
	s.runtime.Play("searches", script)
	draft = s.testable(members{"cases": []members{searches()}})
	s.must(tries(draft.ID, "searches"), &begun)
	s.wait("all tests at K06", func() bool {
		ids, _ := s.runtime.Sessions("searches")
		return len(ids) == 3
	})
	return draft, begun, func() { close(wait) }
}

func TestWithoutTheRuntimeThereIsNoRun(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}})
	stage.runtime.Fail("unavailable.provider")
	if code := stage.do(tries(draft.ID, "searches"), nil); code != "unavailable.provider" {
		t.Errorf("without K06: %q", code)
	}
	var found []runs.Run
	stage.must(request{by: owner, operation: "listTestRuns", draft: draft.ID}, &found)
	if len(found) != 0 {
		t.Errorf("runs %+v", found)
	}
	stage.runtime.Fail("")
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	if run := stage.ends(begun.ID); run.State != runs.Passed {
		t.Errorf("with K06 again %+v", run)
	}
}

func TestARunWaitsForAFreePlace(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}})
	stage.runtime.Fail("unavailable.overloaded")
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	stage.runtime.Fail("")
	if run := stage.ends(begun.ID); run.State != runs.Passed {
		t.Errorf("run %+v", run)
	}
}

func TestARunEndsWithoutAVerdictWhenTheRuntimeFails(t *testing.T) {
	t.Parallel()
	stage := start(t)
	_, begun, release := stage.held()
	defer release()
	stage.runtime.Fail("unavailable.provider")
	run := stage.ends(begun.ID)
	if run.State != runs.Aborted || run.Problem != "k08.unavailable.provider" || run.Report != nil {
		t.Errorf("run %+v", run)
	}
	if proofs := stage.Chain.Entries("k08.test-run"); len(proofs) != 0 {
		t.Errorf("proofs %+v", proofs)
	}
}

func TestAVerdictWithoutProofIsNone(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, begun, release := stage.held()
	stage.Chain.Fail("halted.provider")
	release()
	run := stage.ends(begun.ID)
	if run.State != runs.Aborted || run.Problem != "k08.halted.evidence" || run.Evidence != nil {
		t.Errorf("without the evidence chain %+v", run)
	}
	stage.Chain.Fail("")
	stage.must(tries(draft.ID, "searches"), &begun)
	if run = stage.ends(begun.ID); run.State != runs.Passed || run.Evidence == nil {
		t.Errorf("with the evidence chain %+v", run)
	}
}

func TestNobodyKnowsWhatALostTestHasShown(t *testing.T) {
	t.Parallel()
	stage := start(t)
	_, begun, release := stage.held()
	defer release()
	stage.runtime.Forget()
	run := stage.ends(begun.ID)
	if run.State != runs.Review || run.Report == nil || run.Report.Cases[0].Result != runs.CaseOpen {
		t.Fatalf("run %+v", run)
	}
	for _, test := range run.Report.Cases[0].Tests {
		if test.Result != grading.Inconclusive || test.Reason == "" || test.Transcript != "" {
			t.Errorf("test %+v", test)
		}
	}
}

func TestAStoppedRunHasNoVerdict(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, begun, release := stage.held()
	defer release()
	remove := request{by: owner, operation: "deleteDraft", draft: draft.ID}
	stop := request{by: owner, operation: "stopTestRun", run: begun.ID}
	reader := stop
	reader.by = auditor
	for name, each := range map[string]struct {
		wanted request
		want   string
	}{
		"another run of this state": {tries(draft.ID, "searches"), "conflict.run_active"},
		"without the draft":         {remove, "conflict.state"},
		"stopped by a reader":       {reader, "forbidden.denied"},
	} {
		if code := stage.do(each.wanted, nil); code != each.want {
			t.Errorf("%s: %q", name, code)
		}
	}
	var stopped runs.Run
	stage.must(stop, &stopped)
	if stopped.State != runs.Aborted || stopped.Problem != "" || stopped.Ended.IsZero() {
		t.Errorf("stopped %+v", stopped)
	}
	if code := stage.do(stop, nil); code != "conflict.state" {
		t.Errorf("stopped again: %q", code)
	}
	stage.wait("K06 hears that nobody needs the tests", func() bool {
		ids, stops := stage.runtime.Sessions("searches")
		return stops == len(ids)
	})
	stage.must(remove, nil)
	if code := stage.do(request{by: owner, operation: "getTestRun", run: begun.ID}, nil); code != "invalid.not_found" {
		t.Errorf("a run without its draft: %q", code)
	}
}

func TestAnotherInstanceGoesOnWithARun(t *testing.T) {
	t.Parallel()
	stage := start(t)
	_, begun, release := stage.held()
	if err := stage.unit.Stop(); err != nil {
		t.Fatal(err)
	}
	stage.run()
	release()
	var found runs.Run
	// An instance that ends in the middle of a step keeps the test for a minute.
	for end := time.Now().Add(2 * time.Minute); found.State != runs.Passed; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("run %+v", found)
		}
		found = runs.Run{}
		stage.must(request{by: owner, operation: "getTestRun", run: begun.ID}, &found)
	}
	if orders := stage.runtime.Orders(); len(orders) != 3 {
		t.Errorf("K06 got %+v", orders)
	}
}

func TestADraftBeginsWithTheTestsOfAVersion(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}, "repetitions": 4})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	run := stage.ends(begun.ID)
	other := stage.begun(nil).Entry
	manifest := ofAgent(members{"tools": []string{"crm.search"}})
	for _, entry := range []wire.ID{draft.Entry, other} {
		stage.directory.addVersion(entry, "1.0.0", manifest, members{"test_run": run.ID})
	}
	next := stage.begun(members{"entry": draft.Entry, "version": "1.0.0"})
	var suite drafts.SuiteState
	stage.must(request{by: owner, operation: "getSuite", draft: next.ID}, &suite)
	if next.StateHash != draft.StateHash || len(suite.Suite.Cases) != 1 || suite.Suite.Repetitions != 4 {
		t.Errorf("draft %+v with %+v", next, suite)
	}
	begin := request{by: owner, operation: "createDraft", body: members{"entry": other, "version": "1.0.0"}}
	if code := stage.do(begin, nil); code != "invalid.request" {
		t.Errorf("the tests of another agent: %q", code)
	}
}
