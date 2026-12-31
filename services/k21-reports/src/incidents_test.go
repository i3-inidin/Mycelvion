// Tests of what people and K08 see of incidents, and what people do with them (K21 LLD 2.4).

package main

import (
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// listed returns the incidents that somebody sees.
func (s *stage) listed(by wire.Pseudonym, query url.Values) []incidents.Incident {
	s.t.Helper()
	var found []incidents.Incident
	s.must(request{by: by, operation: "listIncidents", query: query}, &found)
	return found
}

// kinds returns the kinds of the incidents that somebody sees, in their order.
func (s *stage) kinds(by wire.Pseudonym, query url.Values) []signals.Kind {
	s.t.Helper()
	found := []signals.Kind{}
	for _, each := range s.listed(by, query) {
		found = append(found, each.Kind)
	}
	return found
}

// opened waits until a number of incidents is there and returns the newest.
func (s *stage) opened(count int) incidents.Incident {
	s.t.Helper()
	var found []incidents.Incident
	s.wait("incidents", func() bool {
		found = s.listed(admin, nil)
		return len(found) == count
	})
	return found[0]
}

// handled returns the request with which somebody changes the state of an incident.
func handled(by wire.Pseudonym, incident wire.ID, change map[string]any) request {
	return request{by: by, operation: "updateIncident", incident: incident, body: change}
}

func TestEverybodySeesOnlyTheirIncidents(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	about := stage.opened(1)
	traffic.tell("k02", "k02.finding", map[string]any{
		"finding": "trust_anchor_changed", "reference": "idm-main", "evidence": proof,
	})
	platform := stage.opened(2)
	both := []signals.Kind{signals.TrustAnchorChanged, signals.GuardianBlock}
	for by, want := range map[wire.Pseudonym][]signals.Kind{
		admin: both, auditor: both, owner: both[1:], deputy: both[1:], colleague: {}, outsider: {},
	} {
		if found := stage.kinds(by, nil); !slices.Equal(found, want) {
			t.Errorf("%s sees %q", by, found)
		}
	}
	for name, query := range map[string]url.Values{
		"kind": {"kind": {"guardian_block"}}, "severity": {"severity": {"medium"}}, "agent": {"agent": {agent}},
		"page": {"after": {string(platform.ID)}}, "state and page": {"state": {"open"}, "after": {string(platform.ID)}},
	} {
		if found := stage.kinds(admin, query); !slices.Equal(found, both[1:]) {
			t.Errorf("by %s: %q", name, found)
		}
	}
	if found := stage.kinds(admin, url.Values{"limit": {"1"}}); !slices.Equal(found, both[:1]) {
		t.Errorf("the first page %q", found)
	}
	for by, want := range map[wire.Pseudonym]string{owner: "", auditor: "", colleague: "invalid.not_found"} {
		if code := stage.do(request{by: by, operation: "getIncident", incident: about.ID}, nil); code != want {
			t.Errorf("%s reads it: %s", by, code)
		}
	}
}

func TestAnIncidentLeadsToItsSignals(t *testing.T) {
	stage, traffic := startWithEvents(t)
	block := blocked("mail.send")
	block["run"], block["rules"] = some, []string{"content.unknown_recipient"}
	traffic.tell("k20", "k20.blocked", block)
	id := stage.opened(1).ID
	for _, wanted := range []request{{by: owner}, {component: "k08"}} {
		wanted.operation, wanted.incident = "getIncident", id
		var found desk.Detail
		stage.must(wanted, &found)
		if len(found.Signals) != 1 || found.Incident.ID != id || found.Incident.Area != "works" {
			t.Fatalf("incident %+v", found)
		}
		signal := found.Signals[0]
		if signal.Run != some || !slices.Equal(signal.Codes, []string{"token_invalid", "content.unknown_recipient"}) ||
			!slices.Equal(signal.Evidence, []wire.EvidenceRef{proof}) || signal.Area != "" {
			t.Errorf("signal %+v", signal)
		}
	}
	for component, want := range map[string]string{"k09": "forbidden.edge", "k01": "forbidden.denied"} {
		other := request{component: component, operation: "getIncident", incident: id}
		if code := stage.do(other, nil); code != want {
			t.Errorf("%s without a person: %s", component, code)
		}
	}
}

// acknowledging is a change that somebody makes who begins to look at an incident.
var acknowledging = map[string]any{"state": "acknowledged", "note": "looking at it"}

func TestNotEverybodyHandlesAnIncident(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	for by, want := range map[wire.Pseudonym]string{auditor: "forbidden.denied", colleague: "invalid.not_found"} {
		if code := stage.do(handled(by, id, acknowledging), nil); code != want {
			t.Errorf("%s: %s", by, code)
		}
	}
	if code := stage.do(handled(owner, id, map[string]any{"state": "closed"}), nil); code != "invalid.request" {
		t.Errorf("closed without a resolution: %s", code)
	}
}

func TestPeopleAcknowledgeAndCloseTheirIncidents(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	var known, over incidents.Incident
	stage.must(handled(owner, id, acknowledging), &known)
	if known.State != incidents.Acknowledged || known.Acknowledged.IsZero() || known.Note != "looking at it" ||
		known.Evidence == nil || len(known.Consequences) != 1 {
		t.Errorf("acknowledged %+v", known)
	}
	if code := stage.do(handled(deputy, id, acknowledging), nil); code != "conflict.state" {
		t.Errorf("acknowledged twice: %s", code)
	}
	stage.must(handled(deputy, id, map[string]any{"state": "closed", "resolution": "fixed"}), &over)
	if over.State != incidents.Closed || over.Resolution != incidents.Fixed || over.Note != "" {
		t.Errorf("closed %+v", over)
	}
	stage.wait("the event", func() bool { return len(traffic.told("k21.incident.closed")) == 1 })
	if told := traffic.told("k21.incident.closed")[0]; told["resolution"] != "fixed" || told["evidence"] == nil {
		t.Errorf("told %v", told)
	}
	want := []string{"opened medium", "consequence medium notify requested", "acknowledged medium", "closed medium"}
	stage.wait("all entries", func() bool { return len(stage.changes(signals.GuardianBlock)) == len(want) })
	if proven := stage.changes(signals.GuardianBlock); !slices.Equal(slices.Sorted(slices.Values(proven)),
		slices.Sorted(slices.Values(want))) {
		t.Errorf("proven %q", proven)
	}
}

func TestFalsePositivesDoNotRaiseTheSeverity(t *testing.T) {
	stage, traffic := startWithEvents(t)
	for range 2 {
		traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	}
	var first incidents.Incident
	stage.wait("both signals", func() bool {
		first = stage.opened(1)
		return first.Signals == 2
	})
	stage.must(handled(owner, first.ID, map[string]any{"state": "closed", "resolution": "false_positive"}), nil)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	if next := stage.opened(2); next.ID == first.ID || next.Severity != rules.Medium || next.Signals != 1 {
		t.Errorf("the next incident %+v", next)
	}
}

func TestNothingOfAPersonTakesEffectWithoutItsProof(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	stage.Chain.Fail("halted.provider")
	closing := handled(owner, id, map[string]any{"state": "closed", "resolution": "fixed"})
	if code := stage.do(closing, nil); code != "halted.evidence" {
		t.Errorf("without the evidence chain: %s", code)
	}
	if found := stage.opened(1); found.State != incidents.Open {
		t.Errorf("incident %+v", found)
	}
	stage.Chain.Fail("")
	stage.must(closing, nil)
}
