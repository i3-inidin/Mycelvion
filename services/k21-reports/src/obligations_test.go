// Tests of what people have to do until a day (K21 LLD 2.3).

package main

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// owed returns what somebody sees of what has to be done, by its kind.
func (s *stage) owed(by wire.Pseudonym, state obligations.State) map[obligations.Kind]obligations.Obligation {
	s.t.Helper()
	query := url.Values{}
	if state != "" {
		query.Set("state", string(state))
	}
	var found []obligations.Obligation
	s.must(request{by: by, operation: "listObligations", query: query}, &found)
	made := map[obligations.Kind]obligations.Obligation{}
	for _, each := range found {
		made[each.Kind] = each
	}
	return made
}

func TestPeopleSeeWhatTheyHaveToDo(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	about := stage.opened(1)
	owed := stage.owed(owner, "")[obligations.AcknowledgeIncident]
	if owed.Reference != string(about.ID) || owed.Incident != about.ID || owed.Agent != agent ||
		owed.Area != "works" || !slices.Equal(owed.Owners, about.Owners) ||
		owed.Due.Sub(about.Opened.Time) != 72*time.Hour {
		t.Errorf("owed %+v", owed)
	}
	for _, by := range []wire.Pseudonym{colleague, outsider} {
		if found := stage.owed(by, ""); len(found) != 0 {
			t.Errorf("%s sees %+v", by, found)
		}
	}
	unresolved := map[string]any{"execution": some, "token": some, "tool": "crm"}
	traffic.tell("k11", "k11.execution.unresolved", unresolved)
	stage.opened(2)
	var first []obligations.Obligation
	stage.must(request{by: owner, operation: "listObligations", query: url.Values{"limit": {"1"}}}, &first)
	if len(first) != 1 || first[0].Kind != obligations.ResolveExecution || first[0].Reference != some ||
		first[0].Tool != "crm" {
		t.Errorf("the most urgent: %+v", first)
	}
	unresolved["resolved_as"] = "done"
	traffic.tell("k11", "k11.execution.unresolved", unresolved)
	stage.wait("the outcome of the execution", func() bool {
		return stage.owed(owner, obligations.Met)[obligations.ResolveExecution].Reference == some
	})
	stage.must(handled(deputy, about.ID, map[string]any{"state": "acknowledged"}), nil)
	if met := stage.owed(auditor, obligations.Met)[obligations.AcknowledgeIncident]; met.ID != owed.ID {
		t.Errorf("met %+v", met)
	}
}

func TestWhatNobodyHasDoneIsAnIncident(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	about := stage.opened(1)
	stage.change("UPDATE due SET at = now() WHERE duty = 'obligations'")
	missed := stage.opened(2)
	if missed.Kind != signals.ObligationMissed || missed.Severity != rules.Medium || missed.Agent != agent ||
		!slices.Equal(missed.Owners, about.Owners) {
		t.Errorf("incident %+v", missed)
	}
	var found desk.Detail
	stage.must(request{by: owner, operation: "getIncident", incident: missed.ID}, &found)
	if len(found.Signals) != 1 || found.Signals[0].Reference != string(about.ID) ||
		!slices.Equal(found.Signals[0].Codes, []string{"acknowledge_incident"}) {
		t.Errorf("signals %+v", found.Signals)
	}
	if late := stage.owed(owner, obligations.Missed)[obligations.AcknowledgeIncident]; late.Incident != about.ID {
		t.Errorf("missed %+v", late)
	}
	if open := stage.owed(admin, ""); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
}

func TestAnAgentGetsOtherPeople(t *testing.T) {
	stage, traffic := startWithEvents(t)
	due := wire.At(time.Now().Add(14 * 24 * time.Hour))
	traffic.tell("k02", "k02.finding", map[string]any{
		"finding": "agent_orphaned", "agent": agent, "area": "works", "due": due, "evidence": proof,
	})
	stage.opened(1)
	owed := stage.owed(deputy, "")[obligations.ReassignAgent]
	if owed.Reference != agent || !owed.Due.Equal(due.Time) {
		t.Errorf("owed %+v", owed)
	}
	stage.register.handOver(colleague)
	traffic.tell("k02", "k02.finding", map[string]any{
		"finding": "agent_reassigned", "agent": agent, "evidence": proof,
	})
	stage.wait("the new people", func() bool { return len(stage.listed(colleague, nil)) == 1 })
	if met := stage.owed(colleague, obligations.Met)[obligations.ReassignAgent]; met.ID != owed.ID {
		t.Errorf("met %+v", met)
	}
	if found := stage.listed(deputy, nil); len(found) != 0 {
		t.Errorf("somebody who answers no longer sees %+v", found)
	}
}

func TestAnAdmissionHasToBeRenewed(t *testing.T) {
	stage, traffic := startWithEvents(t)
	told := admission("admitted", "")
	told["valid_until"] = inDays(10)
	traffic.tell("k04", "k04.admission.changed", told)
	var owed obligations.Obligation
	stage.wait("the reminder", func() bool {
		owed = stage.owed(owner, "")[obligations.RenewAdmission]
		return owed.Reference == registered
	})
	if owed.Area != "works" || owed.Incident != "" || !slices.Equal(owed.Owners, []wire.Pseudonym{owner, deputy}) {
		t.Errorf("owed %+v", owed)
	}
	if found := stage.owed(outsider, ""); len(found) != 0 {
		t.Errorf("somebody of another area sees %+v", found)
	}
	told["admission"], told["valid_until"] = wire.NewID(), inDays(180)
	traffic.tell("k04", "k04.admission.changed", told)
	stage.wait("the renewal", func() bool {
		return stage.owed(owner, obligations.Met)[obligations.RenewAdmission].ID == owed.ID
	})
}

// K21 does not know who may decide about a legal hold, so operations gets the reminder.
func TestALegalHoldHasToBeReviewed(t *testing.T) {
	stage, traffic := startWithEvents(t)
	day := wire.At(time.Now().Add(-time.Hour))
	about := map[string]any{"hold": some, "area": "works", "due": day}
	traffic.tell("k17", "k17.legal-hold.review-due", about)
	var owed obligations.Obligation
	stage.wait("the reminder", func() bool {
		owed = stage.owed(admin, "")[obligations.ReviewLegalHold]
		return owed.Reference == some
	})
	if owed.Area != "works" || len(owed.Owners) != 0 || owed.Due.Sub(day.Time) != 14*24*time.Hour {
		t.Errorf("owed %+v", owed)
	}
	for _, by := range []wire.Pseudonym{owner, outsider} {
		if found := stage.owed(by, ""); len(found) != 0 {
			t.Errorf("%s sees %+v", by, found)
		}
	}
	traffic.tell("k17", "k17.legal-hold.reviewed", map[string]any{
		"hold": some, "area": "works", "result": "kept", "evidence": proof,
	})
	stage.wait("the review", func() bool {
		return stage.owed(admin, obligations.Met)[obligations.ReviewLegalHold].ID == owed.ID
	})
}

func TestSomebodyLetsAnAgentRunAgain(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	stage.must(retested(owner, id), nil)
	stage.wait("the event that asks K04", func() bool { return len(traffic.blocks("requested")) == 1 })
	traffic.tell("k04", "k04.admission.changed", admission("revalidation", id))
	stage.wait("the block", func() bool { return stage.listed(owner, nil)[0].State == incidents.Revalidating })
	if open := stage.owed(owner, ""); len(open) != 0 {
		t.Errorf("owed while the tests run: %+v", open)
	}
	traffic.tell("k08", "k08.revalidation.passed", map[string]any{
		"revalidation": some, "entry": registered, "version": "1.0.0", "incident": id, "test_run": some,
	})
	confirms := func(state obligations.State) func() bool {
		return func() bool { return stage.owed(owner, state)[obligations.ConfirmRevalidation].Reference == registered }
	}
	stage.wait("the pass", confirms(obligations.Open))
	traffic.tell("k04", "k04.admission.changed", admission("admitted", id))
	stage.wait("the confirmation", confirms(obligations.Met))
}
