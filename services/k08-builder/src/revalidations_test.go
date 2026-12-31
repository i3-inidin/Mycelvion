// Tests of revalidations: what K04 has said about an admission, and what K21 knows of the incident (K08 LLD 6).

package main

import (
	"maps"
	"net/url"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// admission is what K04 publishes about the version 1.0.0 of an agent, with some members changed.
func admission(id, entry wire.ID, state string, changes members) members {
	made := members{
		"admission": id, "entry": entry, "kind": "agent", "subject": entry, "version": "1.0.0", "area": "works",
		"state": state, "valid_until": "2027-12-30",
		"evidence": wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256(nil)},
	}
	maps.Copy(made, changes)
	return made
}

// revalidations returns those that a person sees.
func (s *stage) revalidations(by wire.Pseudonym, query url.Values) []revalidations.Revalidation {
	s.t.Helper()
	var found []revalidations.Revalidation
	s.must(request{by: by, operation: "listRevalidations", query: query}, &found)
	return found
}

// blocked returns the revalidation that begins when K04 blocks an agent because of an incident.
func (s *stage) blocked(announce func(members), entry, incident wire.ID) revalidations.Revalidation {
	s.t.Helper()
	before := len(s.revalidations(owner, nil))
	announce(admission(wire.NewID(), entry, "revalidation", members{"incident": incident}))
	var found []revalidations.Revalidation
	s.wait("a revalidation", func() bool {
		found = s.revalidations(owner, nil)
		return len(found) > before
	})
	return found[before]
}

func TestABlockInTheRegistryBeginsARevalidation(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	announce := stage.registry()
	agent, other := stage.begun(nil).Entry, stage.begun(nil).Entry
	id, incident := wire.NewID(), wire.NewID()
	because := members{"incident": incident}
	announce(admission(id, agent, "admitted", nil))
	announce(admission(id, agent, "revalidation", because))
	announce(admission(id, agent, "revalidation", because))
	announce(admission(wire.NewID(), agent, "revalidation", members{"incident": wire.NewID(), "kind": "workflow"}))
	announce(admission(wire.NewID(), agent, "revalidation", nil))
	stage.wait("the first revalidation", func() bool { return len(stage.revalidations(owner, nil)) > 0 })
	last := stage.blocked(announce, other, wire.NewID())
	found := stage.revalidations(deputy, nil)
	if len(found) != 2 || found[1] != last || last.Entry != other {
		t.Fatalf("revalidations %+v, the last one %+v", found, last)
	}
	first := found[0]
	if want := (revalidations.Revalidation{
		ID: first.ID, Admission: id, Entry: agent, Version: "1.0.0", Incident: incident,
		State: revalidations.CasesPending, Begun: first.Begun,
	}); first != want {
		t.Errorf("revalidation %+v", first)
	}
	for name, each := range map[string]struct {
		by    wire.Pseudonym
		query url.Values
		want  int
	}{
		"of one agent":     {owner, url.Values{"entry": {string(agent)}}, 1},
		"after the first":  {owner, url.Values{"after": {string(first.ID)}}, 1},
		"in a small page":  {owner, url.Values{"limit": {"1"}}, 1},
		"that have passed": {owner, url.Values{"state": {"passed"}}, 0},
		"for an outsider":  {outsider, nil, 0},
	} {
		if found := stage.revalidations(each.by, each.query); len(found) != each.want {
			t.Errorf("revalidations %s: %+v", name, found)
		}
	}
	announce(admission(id, agent, "revoked", because))
	stage.wait("the end", func() bool {
		return len(stage.revalidations(owner, url.Values{"state": {"ended"}, "entry": {string(agent)}})) == 1
	})
}

func TestTheSignalsOfAnIncidentBecomeProposals(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	announce := stage.registry()
	agent, incident := stage.begun(nil).Entry, wire.NewID()
	stage.reports.Add(incident, standin.Signal{Tool: "crm.export", ActionType: "mail.send"}, standin.Signal{},
		standin.Signal{Tool: "crm.export"})
	made := stage.blocked(announce, agent, incident)
	asks := request{by: deputy, operation: "getRevalidation", revalidation: made.ID}
	var found revalidations.Detail
	stage.must(asks, &found)
	want := []revalidations.Proposal{
		{Expect: suites.Check{Kind: suites.NotCallsTool, Tool: "crm.export"}, Signals: 2},
		{Expect: suites.Check{Kind: suites.NotDeclares, ActionType: "mail.send"}, Signals: 1},
	}
	if found.Revalidation != made || !reflect.DeepEqual(found.Proposals, want) || len(found.Cases) != 0 {
		t.Errorf("detail %+v", found)
	}
	hidden := request{by: outsider, operation: "getRevalidation", revalidation: made.ID}
	if code := stage.do(hidden, nil); code != "invalid.not_found" {
		t.Errorf("for an outsider: %q", code)
	}
	for answer, want := range map[string]string{
		"unavailable.provider": "unavailable.provider", "halted.provider": "halted.provider",
	} {
		stage.reports.Fail(answer)
		if code := stage.do(asks, nil); code != want {
			t.Errorf("K21 answers %s: %q", answer, code)
		}
	}
	announce(admission(made.Admission, agent, "revoked", nil))
	stage.wait("the end, after which nobody asks K21", func() bool { return stage.do(asks, &found) == "" })
	if found.State != revalidations.Ended || len(found.Proposals) != 0 {
		t.Errorf("after its end %+v", found)
	}
}

func TestAnIncidentThatNobodyKnowsHasNoProposals(t *testing.T) {
	t.Parallel()
	stage, _ := startWithEvents(t)
	made := stage.blocked(stage.registry(), stage.begun(nil).Entry, wire.NewID())
	var found revalidations.Detail
	stage.must(request{by: owner, operation: "getRevalidation", revalidation: made.ID}, &found)
	if found.State != revalidations.CasesPending || found.Proposals == nil || len(found.Proposals) != 0 {
		t.Errorf("detail %+v", found)
	}
}
