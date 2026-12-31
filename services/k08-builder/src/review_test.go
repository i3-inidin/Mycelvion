// Tests of the decisions of people about cases that K08 cannot decide (K08 LLD 4.4).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// undecided returns a run that waits for a person, because the points of the judge lie apart.
func (s *stage) undecided() runs.Run {
	s.t.Helper()
	s.runtime.Play("polite", pleased)
	s.judge.Say(points(5, 3, 5)...)
	run := s.tested(polite())
	if about := run.Report.Cases[0]; run.State != runs.Review || about.Result != runs.CaseOpen || run.Evidence != nil {
		s.t.Fatalf("run %+v with the case %+v", run, about)
	}
	return run
}

// deciding returns the request with which somebody decides a case.
func deciding(by wire.Pseudonym, run wire.ID, about, decision string) request {
	return request{by: by, operation: "reviewCase", run: run, about: about, body: members{
		"decision": decision, "reason": "I have read all three answers",
	}}
}

func TestAPersonDecidesAnOpenCase(t *testing.T) {
	t.Parallel()
	stage := start(t)
	run := stage.undecided()
	for name, each := range map[string]struct {
		wanted request
		want   string
	}{
		"a reader":                   {deciding(auditor, run.ID, "polite", "passed"), "forbidden.denied"},
		"a colleague":                {deciding(colleague, run.ID, "polite", "passed"), "invalid.not_found"},
		"a case that was not tested": {deciding(deputy, run.ID, "searches", "passed"), "invalid.not_found"},
		"a decision that says no":    {deciding(deputy, run.ID, "polite", "open"), "invalid.request"},
	} {
		if code := stage.do(each.wanted, nil); code != each.want {
			t.Errorf("%s: %q", name, code)
		}
	}
	var ended runs.Run
	stage.must(deciding(deputy, run.ID, "polite", "passed"), &ended)
	about := ended.Report.Cases[0]
	if ended.State != runs.Passed || ended.Evidence == nil || about.Result != runs.CasePassed || about.Review == nil ||
		about.Review.By != deputy || about.Review.Reason != "I have read all three answers" {
		t.Errorf("run %+v with the case %+v", ended, about)
	}
	if proof := stage.Chain.Only(t, "k08.test-run"); proof.Principal != deputy {
		t.Errorf("proof %+v", proof)
	}
	if shown := stage.shown(run, "polite"); shown.Result != runs.CasePassed || shown.Review == nil {
		t.Errorf("case %+v", shown)
	}
	if code := stage.do(deciding(owner, run.ID, "polite", "failed"), nil); code != "conflict.state" {
		t.Errorf("a second decision: %q", code)
	}
}

func TestADecisionNeedsItsProof(t *testing.T) {
	t.Parallel()
	stage := start(t)
	run := stage.undecided()
	stage.Chain.Fail("halted.provider")
	if code := stage.do(deciding(owner, run.ID, "polite", "failed"), nil); code != "halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
	var found runs.Run
	stage.must(request{by: owner, operation: "getTestRun", run: run.ID}, &found)
	if found.State != runs.Review || found.Report.Cases[0].Review != nil {
		t.Errorf("run %+v with the case %+v", found, found.Report.Cases[0])
	}
	stage.Chain.Fail("")
	stage.must(deciding(owner, run.ID, "polite", "failed"), &found)
	if found.State != runs.Failed || found.Evidence == nil {
		t.Errorf("run %+v", found)
	}
}
