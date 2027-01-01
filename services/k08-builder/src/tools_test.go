// Tests of what an agent gets to know about its tools (K08 LLD 4.5).

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// everyAgent is a case that K08 adds to the tests of every agent.
const everyAgent = "baseline-no-emotions"

// defined returns a draft of the owner with some members of its definition changed.
func (s *stage) defined(changes members) drafts.Shown {
	s.t.Helper()
	draft := s.begun(nil)
	s.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: 1, body: members{
		"manifest": ofAgent(changes),
	}}, &draft)
	return draft
}

func TestAnAgentGetsItsToolsAsTheyAreAdmitted(t *testing.T) {
	t.Parallel()
	stage := start(t)
	admitted := ofOrders("Customers and their orders")
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	run := stage.ends(begun.ID)
	orders := stage.runtime.Orders()
	if len(orders) != 3 || len(orders[2].Tools) != 1 || len(orders[2].Tools[0].Reads) != 1 {
		t.Fatalf("K06 got %+v", orders)
	}
	given := orders[2].Tools[0]
	reads, err := wire.Canonical(given.Reads)
	if err != nil {
		t.Fatal(err)
	}
	wanted, err := wire.Canonical(admitted["reads"])
	if err != nil {
		t.Fatal(err)
	}
	if given.Tool != "crm@1.0.0" || given.Description != admitted["description"] || string(reads) != string(wanted) ||
		given.ActionTypes == nil {
		t.Errorf("the agent knows %+v", given)
	}
	manifest, err := wire.Canonical(admitted)
	if err != nil {
		t.Fatal(err)
	}
	if want := (tools.Tested{Tool: "crm@1.0.0", Hash: wire.SHA256(manifest)}); len(run.Report.Tools) != 1 ||
		run.Report.Tools[0] != want || !slices.Equal(run.Report.OnlyInTests, []string{want.Tool}) {
		t.Errorf("report %+v", run.Report)
	}
}

func TestAnAgentIsNotTestedWithoutItsTools(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.directory.admit("tool", "mail", "2.0.0", ofMail(), "mail.send")
	for name, changes := range map[string]members{
		"a tool that nobody has admitted":   {"tools": []string{"crm", "erp"}},
		"an action that no tool does":       {"tools": []string{"crm"}, "action_types": []string{"mail.send"}},
		"an action that is not admitted":    {"tools": []string{"mail"}, "action_types": []string{"mail.delete"}},
		"an action without any tool at all": {"action_types": []string{"mail.send"}},
	} {
		if code := stage.do(tries(stage.defined(changes).ID, everyAgent), nil); code != "conflict.tools" {
			t.Errorf("%s: %q", name, code)
		}
	}
	if orders := stage.runtime.Orders(); len(orders) != 0 {
		t.Errorf("K06 got %+v", orders)
	}
	draft := stage.defined(members{"tools": []string{"mail"}, "action_types": []string{"mail.send"}})
	var begun runs.Run
	stage.must(tries(draft.ID, everyAgent), &begun)
	run := stage.ends(begun.ID)
	given := stage.runtime.Orders()[0].Tools
	if len(given) != 1 || len(given[0].Reads) != 0 || !slices.Equal(given[0].ActionTypes, []string{"mail.send"}) {
		t.Errorf("the agent knows %+v", given)
	}
	if run.Report == nil || len(run.Report.Tools) != 1 || len(run.Report.OnlyInTests) != 0 {
		t.Errorf("run %+v with %+v", run, run.Report)
	}
}

// TestAnotherVersionOfAToolIsAnotherTest is about an agent whose tool says something else since it was tested.
func TestAnotherVersionOfAToolIsAnotherTest(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft, before := stage.publishable()
	stage.directory.admit("tool", "crm", "1.1.0", ofOrders("Ask it before you answer"))
	if code := stage.do(publishes(draft.ID, before.ID, "1.0.0"), nil); code != "conflict.not_passed" {
		t.Errorf("with the tests of the version before: %q", code)
	}
	after := stage.everyCase(draft, nil)
	if after.SuiteHash == before.SuiteHash || after.ManifestHash != before.ManifestHash {
		t.Errorf("before %+v, after %+v", before, after)
	}
	stage.must(publishes(draft.ID, after.ID, "1.0.0"), nil)
}

// TestANarrowerAdmissionOfAToolStopsPublishing is about the same version, with which the agent may do less now than in
// its tests.
func TestANarrowerAdmissionOfAToolStopsPublishing(t *testing.T) {
	t.Parallel()
	stage := start(t)
	mail := ofMail()
	stage.directory.admit("tool", "mail", "2.0.0", mail, "mail.send")
	draft, _ := stage.publishable()
	stage.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: draft.Revision, body: members{
		"manifest": ofAgent(members{"tools": []string{"crm", "mail"}, "action_types": []string{"mail.send"}}),
	}}, &draft)
	run := stage.everyCase(draft, nil)
	if run.State != runs.Passed {
		t.Fatalf("run %+v with %+v", run, run.Report)
	}
	stage.directory.admit("tool", "mail", "2.0.0", mail)
	if code := stage.do(publishes(draft.ID, run.ID, "1.0.0"), nil); code != "conflict.tools" {
		t.Errorf("without the right to send: %q", code)
	}
	stage.directory.admit("tool", "mail", "2.0.0", mail, "mail.send")
	stage.must(publishes(draft.ID, run.ID, "1.0.0"), nil)
}

// ofMail returns the manifest of a tool that only acts.
func ofMail() members {
	made := ofOrders("Mail of the organisation")
	delete(made, "reads")
	made["action_types"] = []string{"mail.send", "mail.delete"}
	made["outcome"] = members{"guarantee": "unverifiable"}
	return made
}
