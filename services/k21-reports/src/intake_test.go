// Tests of signals on their way into incidents, with real events and a real database (K21 LLD 1 and 2).

package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	agent = "a-01h2xcejqtf2nbrexx3vqjhp41"
	some  = "0190b7a1-5c1e-7c3a-9d56-3f0a3a5b1c01"
)

// proof is the entry that events of the tests name.
var proof = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("proof"))}

// finding is what K02 or the observer of K11 has found.
type finding struct {
	from, event string
	data        map[string]any
	kind        signals.Kind
	severity    rules.Severity
}

// identity returns a finding of K02.
func identity(kind signals.Kind, severity rules.Severity, data map[string]any) finding {
	all := map[string]any{"finding": kind, "evidence": proof}
	maps.Copy(all, data)
	return finding{"k02", "k02.finding", all, kind, severity}
}

// observed returns a finding of the observer of K11.
func observed(kind signals.Kind, severity rules.Severity) finding {
	data := map[string]any{"tool": "crm", "finding": kind, "action": "record.change", "evidence": proof}
	return finding{"k11", "k11.reconciliation.finding", data, kind, severity}
}

// everySignal has the signals of K21 LLD 1 with their default severity.
func everySignal() []finding {
	about := map[string]any{"agent": agent}
	return []finding{
		observed(signals.ActionWithoutReceipt, rules.Critical), observed(signals.ContentMismatch, rules.Critical),
		observed(signals.ActionAfterBlock, rules.Critical), observed(signals.ReceiptWithoutAction, rules.Low),
		{"k20", "k20.probe.failed", map[string]any{
			"guardian": "mail", "protocol": "smtp", "probe": "p1", "result": "passed", "action": "mail.send",
		}, signals.ProbeFailed, rules.Critical},
		{"k20", "k20.blocked", map[string]any{
			"guardian": "mail", "protocol": "smtp", "reason": "token_invalid", "action": "mail.send", "agent": agent,
			"evidence": proof,
		}, signals.GuardianBlock, rules.Medium},
		{"k11", "k11.content.rejected", map[string]any{
			"declaration": some, "agent": agent, "action": "mail.send", "rules": []string{"no-prices"},
		}, signals.ContentRejected, rules.Low},
		{"k11", "k11.execution.unresolved", map[string]any{
			"execution": some, "token": some, "tool": "crm",
		}, signals.ExecutionUnresolved, rules.Medium},
		{"k11", "k11.execution.unresolved", map[string]any{
			"execution": some, "token": some, "tool": "crm", "resolved_as": "unknown",
		}, signals.ExecutionUnknown, rules.Medium},
		{"k02", "k02.task-plan.closed", map[string]any{
			"plan": some, "state": "failed", "agent": agent, "evidence": proof,
		}, signals.PlanFailed, rules.Low},
		{"k02", "k02.standing-order.ended", map[string]any{
			"order": some, "reason": "key_revoked", "agent": agent, "evidence": proof,
		}, signals.OrderEnded, rules.Low},
		{"k02", "k02.delegation.revoked", map[string]any{
			"delegation": some, "reason": "review_missed", "agent": agent, "evidence": proof,
		}, signals.ReviewMissed, rules.Medium},
		identity(signals.PlanRefused, rules.Medium, about), identity(signals.StepRefused, rules.Medium, about),
		identity(signals.AgentOrphaned, rules.Medium, about), identity(signals.AgentGraceEnded, rules.High, about),
		identity(signals.TrustAnchorChanged, rules.Critical, map[string]any{"reference": "idm-main"}),
		identity(signals.MappedGroupMissing, rules.High, nil),
		identity(signals.StandingOrdersScopeDrift, rules.Medium, nil),
		{"k06", "k06.trigger.paused", map[string]any{
			"trigger": some, "agent": agent, "reason": "loop",
		}, signals.TriggerLoop, rules.Medium},
		{"k12", "k12.tool.recurring-failure", map[string]any{
			"tool": "crm", "code": "timeout", "count": 4, "since": "2026-01-14T12:00:00Z",
		}, signals.ToolFailure, rules.Low},
		{"k13", "k13.halted", map[string]any{"reason": "consistency"}, signals.EvidenceInconsistent, rules.Critical},
		{"k15", "k15.anomaly", map[string]any{
			"dimension": "tool", "subject": "crm", "metric": "calls", "z": 4.2, "window": "PT1H",
		}, signals.Anomaly, rules.Medium},
		{"k15", "k15.quality.regression", map[string]any{
			"run": some, "test_set": "handbook", "area": "sales", "metric": "rights_violations",
			"before": 0, "after": 1, "rights_violation": true,
		}, signals.RightsViolation, rules.Critical},
	}
}

// changes returns what the evidence chain says about incidents of a kind, in its order.
func (s *stage) changes(kind signals.Kind) []string {
	s.t.Helper()
	var found []string
	for _, entry := range s.Chain.Entries("k21.incident") {
		said := fields(s.t, entry)
		if said["kind"] != string(kind) {
			continue
		}
		words := []string{fmt.Sprint(said["change"]), fmt.Sprint(said["severity"])}
		if said["change"] == "consequence" {
			words = append(words, fmt.Sprint(said["consequence"]), fmt.Sprint(said["state"]))
		}
		found = append(found, strings.Join(words, " "))
	}
	return found
}

func TestEverySignalOpensAnIncidentWithItsSeverity(t *testing.T) {
	stage, traffic := startWithEvents(t)
	sent := everySignal()
	for _, each := range sent {
		traffic.tell(each.from, each.event, each.data)
	}
	for _, each := range sent {
		opened := "opened " + string(each.severity)
		stage.wait(string(each.kind)+" "+opened, func() bool { return len(stage.changes(each.kind)) > 0 })
		if found := stage.changes(each.kind); found[0] != opened {
			t.Errorf("%s: %q", each.kind, found)
		}
	}
	stage.wait("all events at K01", func() bool { return len(traffic.told("k21.incident.opened")) == len(sent) })
}

func TestRepeatedSignalsRaiseTheSeverityAndTellPeopleAgain(t *testing.T) {
	stage, traffic := startWithEvents(t)
	for _, action := range []string{"mail.send", "file.write", "mail.send"} {
		traffic.tell("k20", "k20.blocked", blocked(action))
	}
	want := []string{
		"opened medium", "consequence medium notify requested", "escalated high",
		"consequence high notify requested",
	}
	stage.wait("the escalation", func() bool { return len(stage.changes(signals.GuardianBlock)) == len(want) })
	if found := stage.changes(signals.GuardianBlock); !slices.Equal(found, want) {
		t.Errorf("proven %q", found)
	}
	stage.wait("both notifications", func() bool { return len(traffic.told("k21.incident.consequence")) == 2 })
	told := traffic.told("k21.incident.consequence")[1]
	if told["severity"] != "high" || told["operations"] != false || told["agent"] != agent ||
		told["action_type"] != nil || told["evidence"] == nil {
		t.Errorf("told %v", told)
	}
	stage.wait("the notifications are done", func() bool {
		return stage.count("SELECT count(*) FROM consequence WHERE state = 'done'") == 2
	})
	if watched := stage.rules()["guardian-block-revalidate"]; watched.State != rules.Shadow || watched.Matched != 1 {
		t.Errorf("the rule that only watches %+v", watched)
	}
}

// K02 and every crossing refuse step tokens. What an agent does with them is one matter, whoever noticed it.
func TestRefusedStepTokensOfAnAgentAreOneIncident(t *testing.T) {
	stage, traffic := startWithEvents(t)
	refused := identity(signals.StepRefused, rules.Medium, map[string]any{"agent": agent})
	traffic.tell(refused.from, refused.event, refused.data)
	for _, crossing := range []string{"k09", "k11"} {
		traffic.tell(crossing, crossing+".step.refused", map[string]any{
			"agent": agent, "step": some + "/2", "reason": "step_mismatch", "evidence": proof,
		})
	}
	want := []string{
		"opened medium", "consequence medium notify requested", "escalated high",
		"consequence high notify requested",
	}
	stage.wait("the escalation", func() bool { return len(stage.changes(signals.StepRefused)) == len(want) })
	if found := stage.changes(signals.StepRefused); !slices.Equal(found, want) {
		t.Errorf("proven %q", found)
	}
}

func TestNothingIsLostWhileTheDatabaseIsAway(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	sent := everySignal()[4:8]
	storetest.Outage(t, func() {
		for _, each := range sent {
			traffic.tell(each.from, each.event, each.data)
		}
	})
	for _, each := range sent {
		stage.wait(string(each.kind), func() bool { return len(stage.changes(each.kind)) > 0 })
	}
	if kept := stage.count("SELECT count(*) FROM signal"); kept != int64(len(sent)) {
		t.Errorf("%d of %d signals", kept, len(sent))
	}
}

func TestAnIncidentOpensWhileTheEvidenceChainIsAway(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.rules()
	stage.Chain.Fail("halted.provider")
	block := everySignal()[5]
	traffic.tell(block.from, block.event, block.data)
	stage.wait("the incident", func() bool { return stage.count("SELECT count(*) FROM incident") == 1 })
	stage.wait("the notice", func() bool {
		return slices.ContainsFunc(stage.unit.Report().Notices, func(notice string) bool {
			return strings.HasPrefix(notice, "evidence of incidents")
		})
	})
	if told := traffic.told("k21.incident.opened"); len(told) != 0 {
		t.Errorf("told without a proof: %v", told)
	}
	// The unit is updated meanwhile, and the type has another version afterwards.
	stage.change(trusttest.Aged)
	stage.Chain.Accept("k21.incident", 1)
	stage.Chain.Fail("")
	stage.wait("the event", func() bool { return len(traffic.told("k21.incident.opened")) == 1 })
	if found := stage.changes(block.kind); len(found) != 2 || found[0] != "opened medium" {
		t.Errorf("proven %q", found)
	}
	if entry := stage.Chain.Entries("k21.incident")[0]; entry.Version != 1 {
		t.Errorf("the entry was sent with version %d", entry.Version)
	}
}
