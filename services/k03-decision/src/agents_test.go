// Tests of the running unit with an agent that acts for Anna: K02 knows it, K04 has admitted it, and a plan
// has a step for what it does.

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/identity"
)

// helper is an agent that finds things in the knowledge of the area.
const helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp44"

// hire lets helper read for Anna and returns what its tokens say.
func (s *stage) hire() callctx.Token {
	manifest, entry := wire.SHA256([]byte("manifest")), string(wire.NewID())
	runtime, delegation, plan := wire.NewID(), wire.NewID(), wire.NewID()
	s.directory.add(helper, map[string]any{
		"kind": "agent", "state": "active", "areas": []string{"default"}, "groups": []string{},
		"agent": map[string]any{"autonomy_ceiling": "supervised", "blocked": []string{}, "admission_ref": entry},
	})
	s.directory.give(helper, "runtime", string(runtime), map[string]any{
		"id": runtime, "manifest_hash": manifest, "environment": "production",
	})
	s.delegate(delegation, "active")
	s.directory.give(anna, "step", string(plan)+"/1", map[string]any{
		"open": true, "planned": map[string]any{
			"number": 1, "crossing": "k09", "kind": "read", "action": "search", "target": "k09:knowledge",
			"scopes": []string{"read:knowledge"}, "data_class": "internal", "estimate": 10,
		},
	})
	s.register.admitAgent(entry, map[string]any{
		"admitted": true, "state": "admitted", "max_age": 60, "manifest_hash": manifest, "risk_class": "limited",
		"limits": map[string]any{"data_classes": []string{"public", "internal"}, "autonomy_ceiling": "supervised"},
	})
	return callctx.Token{
		Subject: anna, Actor: &callctx.Actor{Subject: helper, Runtime: runtime}, Delegation: delegation,
		Scope: "read:knowledge", Autonomy: "supervised", Step: &callctx.Step{Plan: plan, Number: 1, Attempt: 1},
	}
}

// delegate sets the state of a delegation of Anna to helper.
func (s *stage) delegate(delegation wire.ID, state string) {
	s.directory.give(anna, "delegation", string(delegation), map[string]any{
		"id": delegation, "agent": helper, "area": "default", "scopes": []string{"read:knowledge"},
		"mode": "interactive", "autonomy": "supervised", "state": state,
	})
}

// agentReads asks as K09 does for an agent that wants to read what Anna may read.
func (s *stage) agentReads(claims callctx.Token) (decision.Decision, error) {
	s.t.Helper()
	asks := decision.NewClient(s.calls("k09", claims), servicetest.Catalogue(s.t, "k09"))
	question := decision.Question{Action: "read", Resource: document("doc-1", "g-team")}
	return asks.Decide(under(s.t, "act-on-behalf"), question)
}

func TestAgentReadsWhatThePersonMayRead(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	claims := stage.hire()
	decided, err := stage.agentReads(claims)
	if err != nil || !decided.Allowed() {
		t.Fatalf("decision %+v, %v", decided, err)
	}
	entry := stage.Chain.Only(t, "f.access")
	named := fieldsOf(t, entry)["delegation"] == string(claims.Delegation)
	if entry.Principal != anna || entry.Actor != helper || !named {
		t.Errorf("entry of %s for %s: %s", entry.Actor, entry.Principal, entry.Fields)
	}
}

func TestAgentIsStoppedByWhatK02DoesNotConfirm(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	known := stage.hire()
	stranger, elsewhere, unplanned, other := known, known, known, known
	stranger.Actor = &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp48", Runtime: known.Actor.Runtime}
	elsewhere.Actor = &callctx.Actor{Subject: helper, Runtime: wire.NewID()}
	unplanned.Step = &callctx.Step{Plan: known.Step.Plan, Number: 2, Attempt: 1}
	other.Delegation = wire.NewID()
	for reason, claims := range map[string]callctx.Token{
		"agent_unknown": stranger, "agent_inactive": elsewhere, "step_missing": unplanned, "delegation_unknown": other,
	} {
		before := len(stage.Chain.Entries("f.access"))
		decided, err := stage.agentReads(claims)
		if err != nil || decided.Allowed() {
			t.Fatalf("%s: decision %+v, %v", reason, decided, err)
		}
		entries := stage.Chain.Entries("f.access")
		fields := fieldsOf(t, entries[len(entries)-1])
		if len(entries) != before+1 || fields["step"] != 4.0 || fields["reason"] != reason {
			t.Errorf("%s: entry %v", reason, fields)
		}
	}
	stage.directory.fail("halted.provider")
	fresh := known
	fresh.Delegation = wire.NewID()
	_, err := stage.agentReads(fresh)
	if received, answered := client.Received(err); !answered || received.Code != "k03.halted.provider" {
		t.Errorf("without K02: %v", err)
	}
}

func TestReportedCutOffStopsAnAgentAtOnce(t *testing.T) {
	stage, reports := listening(t, "k02", identity.Events)
	claims := stage.hire()
	allowed := func() bool {
		decided, err := stage.agentReads(claims)
		if err != nil {
			t.Fatal(err)
		}
		return decided.Allowed()
	}
	if !allowed() {
		t.Fatal("the agent may not read at first")
	}
	stage.delegate(claims.Delegation, "revoked")
	if !allowed() {
		t.Fatal("the unit asks K02 for every question")
	}
	publish(t, reports, "k02.revocation", map[string]any{
		"kind": "delegation", "id": claims.Delegation, "revoked_before": wire.Now(),
	})
	soon(t, "the end of a delegation", func() bool { return !allowed() })
}
