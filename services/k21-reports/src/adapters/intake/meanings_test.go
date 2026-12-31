package intake

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	agent = "a-01h2xcejqtf2nbrexx3vqjhp41"
	some  = "0190b7a1-5c1e-7c3a-9d56-3f0a3a5b1c01"
)

// proof is the entry that events of the tests name.
var proof = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("proof"))}

// sent returns the signal of an event that a component has sent.
func sent(t *testing.T, from *contract.Contract, kind string, data map[string]any) *signals.Signal {
	t.Helper()
	event, err := events.New(from, "spiffe://test/"+from.Component(), wire.NewID(), kind, data)
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	signal, err := read(event)
	if err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	return signal
}

func TestWhatGoesItsNormalWayIsNoSignal(t *testing.T) {
	for name, one := range map[string]struct {
		from *contract.Contract
		kind string
		data map[string]any
	}{
		"a delegation that the person took back": {Identity, "k02.delegation.revoked", map[string]any{
			"delegation": some, "reason": "delegator", "evidence": proof,
		}},
		"a standing order that the signer ended": {Identity, "k02.standing-order.ended", map[string]any{
			"order": some, "reason": "signer", "evidence": proof,
		}},
		"a finished plan": {Identity, "k02.task-plan.closed", map[string]any{
			"plan": some, "state": "closed", "evidence": proof,
		}},
		"an agent with somebody new": {Identity, "k02.finding", map[string]any{
			"finding": "agent_reassigned", "agent": agent, "evidence": proof,
		}},
		"a trigger that waits for the end of a halt": {Runtime, "k06.trigger.paused", map[string]any{
			"trigger": some, "agent": agent, "reason": "halt",
		}},
		"an execution whose outcome is known now": {Actions, "k11.execution.unresolved", map[string]any{
			"execution": some, "token": some, "resolved_as": "done",
		}},
		"an evidence chain that waits for its log": {Evidence, "k13.halted", map[string]any{"reason": "log"}},
		"a quality regression without a violation": {Quality, "k15.quality.regression", map[string]any{
			"run": some, "test_set": "handbook", "area": "sales", "metric": "correct_answers",
			"before": 90, "after": 70, "rights_violation": false,
		}},
	} {
		if signal := sent(t, one.from, one.kind, one.data); signal != nil {
			t.Errorf("%s is the signal %+v", name, *signal)
		}
	}
}

func TestAnAddressInATargetNeverReachesK21(t *testing.T) {
	signal := sent(t, Actions, "k11.reconciliation.finding", map[string]any{
		"tool": "mail", "finding": "action_without_receipt", "action": "mail.send",
		"target_ref": "sent/anna@example.org/42",
	})
	if signal == nil || signal.Tool != "mail" || signal.ActionType != "mail.send" ||
		strings.Contains(fmt.Sprintf("%+v", *signal), "anna") {
		t.Errorf("signal %+v", signal)
	}
}

func TestAnAnomalyIsAboutWhatItNames(t *testing.T) {
	for dimension, want := range map[string]signals.Subject{
		"agent": {Agent: agent}, "tool": {Tool: agent}, "action_type": {ActionType: agent},
		"component": {Reference: agent},
	} {
		signal := sent(t, Quality, "k15.anomaly", map[string]any{
			"dimension": dimension, "subject": agent, "metric": "refused", "code": "k11.forbidden.denied",
			"z": 5.1, "window": "PT1H",
		})
		if signal.Subject != want || !slices.Equal(signal.Codes, []string{"refused", "k11.forbidden.denied"}) {
			t.Errorf("%s: %+v", dimension, *signal)
		}
	}
}

func TestEveryCrossingSaysWhoseStepTokenItRefused(t *testing.T) {
	for _, crossing := range []*contract.Contract{Assistant, Knowledge, Models, Actions} {
		signal := sent(t, crossing, crossing.Component()+".step.refused", map[string]any{
			"agent": agent, "step": some + "/3", "reason": "token_consumed", "run": some, "area": "works",
			"evidence": proof,
		})
		want := signals.Subject{Agent: agent, Reference: some + "/3", Area: "works"}
		if signal.Kind != signals.StepRefused || signal.Source != crossing.Component() ||
			signal.Subject != want || signal.Run != some || signal.Evidence[0] != proof ||
			!slices.Equal(signal.Codes, []string{"token_consumed"}) {
			t.Errorf("%s: %+v", crossing.Component(), *signal)
		}
	}
}

func TestASignalKeepsItsRunAndItsProof(t *testing.T) {
	signal := sent(t, Actions, "k11.execution.unresolved", map[string]any{
		"execution": some, "token": some, "run": some, "tool": "crm", "agent": agent, "evidence": proof,
	})
	if signal.Kind != signals.ExecutionUnresolved || signal.Source != "k11" || signal.Run != some ||
		signal.Reference != some || len(signal.Evidence) != 1 || signal.Evidence[0] != proof {
		t.Errorf("signal %+v", *signal)
	}
}
