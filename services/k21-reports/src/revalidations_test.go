// Tests of agents that have to pass their tests again (K21 LLD 2.2).

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// inDays returns a day from now on, as K04 writes it.
func inDays(count int) string { return time.Now().AddDate(0, 0, count).Format(time.DateOnly) }

// admission is what K04 tells about the admission of the agent.
func admission(state string, incident wire.ID) map[string]any {
	made := map[string]any{
		"admission": some, "entry": registered, "kind": "agent", "subject": registered, "version": "1.0.0",
		"area": "works", "state": state, "valid_until": inDays(180), "evidence": proof,
	}
	if incident != "" {
		made["incident"] = incident
	}
	return made
}

// retested returns the request with which somebody sends the agent of an incident to its tests again.
func retested(by wire.Pseudonym, incident wire.ID) request {
	return request{by: by, operation: "revalidateIncident", incident: incident, key: string(wire.NewID())}
}

// blocks returns what K01 and K04 heard about revalidations, by their state.
func (r *traffic) blocks(state string) []map[string]any {
	r.stage.t.Helper()
	return slices.DeleteFunc(r.told("k21.incident.consequence"), func(told map[string]any) bool {
		return told["consequence"] != "revalidate" || told["state"] != state
	})
}

func TestAPersonSendsAnAgentToItsTestsAgain(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	for by, want := range map[wire.Pseudonym]string{auditor: "forbidden.denied", colleague: "invalid.not_found"} {
		if code := stage.do(retested(by, id), nil); code != want {
			t.Errorf("%s: %s", by, code)
		}
	}
	var asked incidents.Incident
	stage.must(retested(owner, id), &asked)
	block, found := asked.Consequence(func(each incidents.Taken) bool { return each.Consequence == rules.Revalidate })
	if !found || block.State != incidents.Requested || block.Target != agent || block.Rule != "" ||
		asked.State != incidents.Open || asked.Evidence == nil {
		t.Errorf("asked for %+v", asked)
	}
	if code := stage.do(retested(deputy, id), nil); code != "conflict.state" {
		t.Errorf("asked for twice: %s", code)
	}
	stage.wait("the event that asks K04", func() bool { return len(traffic.blocks("requested")) == 1 })
	if told := traffic.blocks("requested")[0]; told["entry"] != registered || told["incident"] != string(id) ||
		told["agent"] != agent {
		t.Errorf("told %v", told)
	}
	for _, one := range []struct {
		said  string
		state incidents.State
	}{{"revalidation", incidents.Revalidating}, {"admitted", incidents.Acknowledged}} {
		traffic.tell("k04", "k04.admission.changed", admission(one.said, id))
		stage.wait("the incident is "+string(one.state), func() bool {
			return stage.listed(owner, nil)[0].State == one.state
		})
	}
	stage.wait("the events", func() bool {
		return len(traffic.blocks("done")) == 1 && len(traffic.blocks("ended")) == 1
	})
}

func TestOnlyAnAgentHasTests(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k02", "k02.finding", map[string]any{
		"finding": "trust_anchor_changed", "reference": "idm-main", "evidence": proof,
	})
	if code := stage.do(retested(admin, stage.opened(1).ID), nil); code != "invalid.no_agent" {
		t.Errorf("answer %s", code)
	}
}

func TestARuleSendsAnAgentToItsTestsAgain(t *testing.T) {
	stage, traffic := startConfigured(t, `{"rules":[{"state":"active","rule":{
		"id":"guardian-block-revalidate","pattern":{"kind":"guardian_block","threshold":1,"window_hours":24},
		"severity":"high","consequences":["revalidate"]}}]}`)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	stage.wait("the event that asks K04", func() bool { return len(traffic.blocks("requested")) == 1 })
	told := traffic.blocks("requested")[0]
	if told["entry"] != registered || told["severity"] != "high" {
		t.Errorf("told %v", told)
	}
	want := "consequence high revalidate requested"
	if found := stage.changes(signals.GuardianBlock); !slices.Contains(found, want) {
		t.Errorf("proven %q", found)
	}
}

func TestWhatK04DoesNotBlockIsNoIncident(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	for index, one := range []struct{ state, origin, code string }{
		{"suspended", "human", "k21.conflict.not_admitted"}, {"admitted", "external", "k21.invalid.no_tests"},
	} {
		stage.register.admit(one.state, one.origin)
		stage.must(retested(owner, id), nil)
		stage.wait("the end with "+one.code, func() bool { return len(traffic.blocks("failed")) == index+1 })
		found := stage.listed(owner, nil)
		_, said := found[0].Consequence(func(each incidents.Taken) bool { return each.Code == one.code })
		if len(found) != 1 || !said || found[0].State != incidents.Open {
			t.Errorf("incidents %+v", found)
		}
	}
	if asked := traffic.blocks("requested"); len(asked) != 0 {
		t.Errorf("K04 was asked: %v", asked)
	}
}

func TestASilentK04IsAnIncidentOnlyWhenTheAgentMayRun(t *testing.T) {
	const timeIsOver = "UPDATE due SET at = now() WHERE duty = 'unconfirmed revalidations'"
	stage, traffic := startWithEvents(t)
	traffic.tell("k20", "k20.blocked", blocked("mail.send"))
	id := stage.opened(1).ID
	ask := func(times int) {
		stage.must(retested(owner, id), nil)
		stage.wait("the event that asks K04", func() bool { return len(traffic.blocks("requested")) == times })
	}
	ask(1)
	stage.register.admit("suspended", "human")
	stage.change(timeIsOver)
	stage.wait("the end without an incident", func() bool { return len(traffic.blocks("failed")) == 1 })
	stage.register.admit("admitted", "human")
	ask(2)
	stage.change(timeIsOver)
	failed := stage.opened(2)
	if failed.Kind != signals.ConsequenceFailed || failed.Severity != rules.Critical || failed.Agent != agent {
		t.Errorf("incident %+v", failed)
	}
}
