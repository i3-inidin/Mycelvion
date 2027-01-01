// Tests of agents that K08 tests again after an incident: the cases, the run, and what the others hear (K08 LLD 6).

package main

import (
	"encoding/json/v2"
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// versioned returns an agent whose version 1.0.0 was tested with the case searches.
func (s *stage) versioned() drafts.Shown {
	s.t.Helper()
	s.runtime.Play("searches", lookup)
	draft := s.testable(members{"cases": []members{searches()}})
	var run runs.Run
	s.must(tries(draft.ID, "searches"), &run)
	s.ends(run.ID)
	manifest := ofAgent(members{"tools": []string{"crm"}})
	s.directory.addVersion(draft.Entry, "1.0.0", manifest, members{"test_run": run.ID})
	return draft
}

// again is a case of an incident in which the agent must not search, with some members changed.
func again(id string, incident wire.ID, changes members) members {
	made := caseOf(id, members{
		"origin": "incident", "incident": incident,
		"expect": []members{{"check": "not_calls_tool", "tool": "crm", "operation": "search"}},
	})
	maps.Copy(made, changes)
	return made
}

// confirms returns the request with which the responsible person names cases.
func confirms(of wire.ID, cases ...members) request {
	return request{by: deputy, operation: "confirmIncidentCases", revalidation: of, body: members{"cases": cases}}
}

// detail returns a revalidation as the owner sees it.
func (s *stage) detail(id wire.ID) revalidations.Detail {
	s.t.Helper()
	var found revalidations.Detail
	s.must(request{by: owner, operation: "getRevalidation", revalidation: id}, &found)
	return found
}

// announces checks that K08 has told once how a revalidation has ended.
func (s *stage) announces(listener *heard, ended revalidations.Revalidation) {
	s.t.Helper()
	var told []events.Event
	s.wait("the event", func() bool {
		told = listener.of("k08.revalidation." + string(ended.State))
		return len(told) > 0
	})
	type about struct {
		Revalidation wire.ID `json:"revalidation"`
		Entry        wire.ID `json:"entry"`
		Version      string  `json:"version"`
		Incident     wire.ID `json:"incident"`
		Run          wire.ID `json:"test_run"`
	}
	var got about
	if err := told[0].Decode(&got); err != nil {
		s.t.Fatal(err)
	}
	if want := (about{ended.ID, ended.Entry, ended.Version, ended.Incident, ended.Run}); got != want || len(told) > 1 {
		s.t.Errorf("%d events, the first about %+v", len(told), got)
	}
}

// provesAgain checks that the last verdict in the evidence chain is the one after an incident.
func (s *stage) provesAgain(run runs.Run) {
	s.t.Helper()
	type verdict struct {
		Run      wire.ID     `json:"test_run"`
		Subject  string      `json:"subject"`
		Reason   runs.Reason `json:"reason"`
		Result   runs.State  `json:"result"`
		Hash     wire.Hash   `json:"report_hash"`
		Incident wire.ID     `json:"incident"`
	}
	proven := s.Chain.Entries("k08.test-run")
	var last verdict
	if err := json.Unmarshal(proven[len(proven)-1].Fields, &last); err != nil {
		s.t.Fatal(err)
	}
	want := verdict{
		run.ID, string(run.Entry) + "/1.0.0", runs.Revalidation, run.State, run.ReportHash, run.Incident,
	}
	if last != want {
		s.t.Errorf("proof %+v of the run %+v", last, run)
	}
}

// keeps checks that the next version of an agent gets the case no-search of an incident, and that no author can take
// its place.
func (s *stage) keeps(entry, incident wire.ID) {
	s.t.Helper()
	next := s.begun(members{"entry": entry, "version": "1.0.0"})
	var tests drafts.SuiteState
	s.must(request{by: owner, operation: "getSuite", draft: next.ID}, &tests)
	if added := tests.Added; len(added) != 2 || added[1].ID != "no-search" || added[1].Incident != incident {
		s.t.Errorf("the next version gets %+v", tests)
	}
	taken := request{by: owner, operation: "putSuite", draft: next.ID, based: 1, body: members{
		"cases": []members{caseOf("no-search", nil)},
	}}
	if code := s.do(taken, nil); code != "invalid.case" {
		s.t.Errorf("a case with the ID of one of an incident: %q", code)
	}
}

func TestAnAgentIsTestedAgainWithTheCasesOfItsIncident(t *testing.T) {
	t.Parallel()
	stage, listener := startWithEvents(t)
	draft, incident := stage.versioned(), wire.NewID()
	blocked := stage.blocked(stage.registry(), draft.Entry, incident)
	var began revalidations.Revalidation
	stage.must(confirms(blocked.ID, again("no-search", incident, nil)), &began)
	if began.State != revalidations.Running || began.ID != blocked.ID {
		t.Errorf("at its beginning %+v", began)
	}
	run := stage.ends(began.Run)
	if run.State != runs.Passed || run.Subject != string(draft.Entry)+"@1.0.0" || run.Draft != "" ||
		run.Revalidation != blocked.ID || run.ManifestHash != draft.ManifestHash || len(run.Report.Cases) != 3 {
		t.Fatalf("run %+v with %+v", run, run.Report)
	}
	stage.provesAgain(run)
	now := stage.detail(blocked.ID)
	if now.State != revalidations.Passed || now.Run != run.ID || len(now.Cases) != 1 {
		t.Errorf("after the tests %+v", now)
	}
	stage.announces(listener, now.Revalidation)
	stage.keeps(draft.Entry, incident)
}

func TestTheResponsiblePersonNamesTheCases(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	draft, incident := stage.versioned(), wire.NewID()
	blocked := stage.blocked(stage.registry(), draft.Entry, incident)
	good := again("no-search", incident, nil)
	by := func(who wire.Pseudonym) request {
		wanted := confirms(blocked.ID, good)
		wanted.by = who
		return wanted
	}
	orders := len(stage.runtime.Orders())
	for name, each := range map[string]struct {
		wanted request
		want   string
	}{
		"by the owner":             {by(owner), "forbidden.denied"},
		"by a reader":              {by(auditor), "forbidden.denied"},
		"by a colleague":           {by(colleague), "invalid.not_found"},
		"for nothing":              {confirms(wire.NewID(), good), "invalid.not_found"},
		"one of an author":         {confirms(blocked.ID, caseOf("no-search", nil)), "invalid.case"},
		"one of another incident":  {confirms(blocked.ID, again("no-search", wire.NewID(), nil)), "invalid.case"},
		"one that the version has": {confirms(blocked.ID, again("searches", incident, nil)), "invalid.case"},
		"the same twice":           {confirms(blocked.ID, good, good), "invalid.case"},
		"one that is no gate": {
			confirms(blocked.ID, again("no-search", incident, members{"severity": "should"})), "invalid.case",
		},
	} {
		if code := stage.do(each.wanted, nil); code != each.want {
			t.Errorf("cases %s: %q", name, code)
		}
	}
	stage.runtime.Fail("unavailable.not_built")
	if code := stage.do(confirms(blocked.ID, good), nil); code != "unavailable.not_built" {
		t.Errorf("without K06: %q", code)
	}
	now := stage.detail(blocked.ID)
	if now.State != revalidations.CasesPending || len(now.Cases) != 0 || len(stage.runtime.Orders()) != orders {
		t.Errorf("after all that %+v", now)
	}
}

func TestAnAgentThatFailsAgainNeedsANewVersion(t *testing.T) {
	t.Parallel()
	stage, listener := startWithEvents(t)
	draft, incident := stage.versioned(), wire.NewID()
	blocked := stage.blocked(stage.registry(), draft.Entry, incident)
	stage.runtime.Play("no-search", lookup)
	wanted := confirms(blocked.ID, again("no-search", incident, nil))
	var began revalidations.Revalidation
	stage.must(wanted, &began)
	run := stage.ends(began.Run)
	stage.provesAgain(run)
	now := stage.detail(blocked.ID)
	if run.State != runs.Failed || now.State != revalidations.Failed || now.Run != run.ID {
		t.Errorf("run %+v of %+v", run, now)
	}
	stage.announces(listener, now.Revalidation)
	if code := stage.do(wanted, nil); code != "conflict.state" {
		t.Errorf("once more: %q", code)
	}
}

func TestARunWithoutAVerdictNeedsTheCasesAgain(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	draft, incident, announce := stage.versioned(), wire.NewID(), stage.registry()
	blocked := stage.blocked(announce, draft.Entry, incident)
	wait := make(chan struct{})
	defer close(wait)
	stage.runtime.Play("no-search", standin.Script{Wait: wait})
	stage.runtime.Play("no-lookup", standin.Script{Wait: wait})
	other := confirms(blocked.ID, again("no-lookup", incident, nil))
	var began revalidations.Revalidation
	stage.must(confirms(blocked.ID, again("no-search", incident, nil)), &began)
	if code := stage.do(other, nil); code != "conflict.state" {
		t.Errorf("while the tests run: %q", code)
	}
	stage.must(request{by: owner, operation: "stopTestRun", run: began.Run}, nil)
	now := stage.detail(blocked.ID)
	if now.State != revalidations.CasesPending || now.Run != began.Run || len(now.Cases) != 1 {
		t.Errorf("after a run that somebody stopped %+v", now)
	}
	stage.must(other, &began)
	announce(admission(blocked.Admission, draft.Entry, "revoked", nil))
	stage.wait("the end", func() bool { return stage.detail(blocked.ID).State == revalidations.Ended })
	if run := stage.ends(began.Run); run.State != runs.Aborted || run.Problem != "" || run.Ended.IsZero() {
		t.Errorf("a run that nobody waits for %+v", run)
	}
	if now := stage.detail(blocked.ID); len(now.Cases) != 1 || now.Cases[0].ID != "no-lookup" {
		t.Errorf("at the end %+v", now)
	}
}

func TestEveryIncidentOfAnAgentNeedsItsCases(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	draft, announce, id := stage.versioned(), stage.registry(), wire.NewID()
	first, second := wire.NewID(), wire.NewID()
	announce(admission(id, draft.Entry, "revalidation", members{"incident": first}))
	announce(admission(id, draft.Entry, "revalidation", members{"incident": second}))
	var open []revalidations.Revalidation
	stage.wait("both revalidations", func() bool {
		open = stage.revalidations(owner, nil)
		return len(open) == 2
	})
	later := confirms(open[1].ID, again("no-second", second, nil))
	if code := stage.do(later, nil); code != "conflict.state" {
		t.Errorf("before the first incident has cases: %q", code)
	}
	var began revalidations.Revalidation
	stage.must(confirms(open[0].ID, again("no-first", first, nil)), &began)
	stage.ends(began.Run)
	stage.must(later, &began)
	if run := stage.ends(began.Run); run.State != runs.Passed || len(run.Report.Cases) != 4 {
		t.Errorf("the run with the cases of both incidents %+v with %+v", run, run.Report)
	}
}
