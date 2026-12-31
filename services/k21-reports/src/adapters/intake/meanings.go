// What the events of other components mean as signals.

package intake

import (
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// content has what K21 reads from events. Each has only some of it.
type content struct {
	Agent     string            `json:"agent"`
	Tool      string            `json:"tool"`
	Action    string            `json:"action"`
	Area      wire.Area         `json:"area"`
	Reference string            `json:"reference"`
	Run       wire.ID           `json:"run"`
	Evidence  *wire.EvidenceRef `json:"evidence"`
	Finding   string            `json:"finding"`
	Reason    string            `json:"reason"`
	State     string            `json:"state"`
	Code      string            `json:"code"`
	Rules     []string          `json:"rules"`

	// Due is the end of the time in which somebody has to take over an agent.
	Due wire.Timestamp `json:"due"`

	Execution   string `json:"execution"`
	ResolvedAs  string `json:"resolved_as"`
	Declaration string `json:"declaration"`
	Receipt     string `json:"receipt"`
	Plan        string `json:"plan"`
	Step        string `json:"step"`
	Order       string `json:"order"`
	Delegation  string `json:"delegation"`
	Trigger     string `json:"trigger"`
	Guardian    string `json:"guardian"`
	Probe       string `json:"probe"`
	Result      string `json:"result"`

	Dimension       string `json:"dimension"`
	Subject         string `json:"subject"`
	Metric          string `json:"metric"`
	RightsViolation bool   `json:"rights_violation"`
}

// meaning is a signal without what all have in common; it is empty when an event is none.
type meaning struct {
	kind      signals.Kind
	reference string
	codes     []string
}

// meanings says for the types of events what they mean. An event of any other type is no signal.
var meanings = map[string]func(data *content) meaning{
	"k02.delegation.revoked":     delegationRevoked,
	"k02.standing-order.ended":   orderEnded,
	"k02.task-plan.closed":       planClosed,
	"k02.finding":                identityFinding,
	"k05.step.refused":           stepRefused,
	"k06.trigger.paused":         triggerPaused,
	"k09.step.refused":           stepRefused,
	"k10.step.refused":           stepRefused,
	"k11.content.rejected":       contentRejected,
	"k11.execution.unresolved":   executionUnresolved,
	"k11.reconciliation.finding": reconciliation,
	"k11.step.refused":           stepRefused,
	"k12.tool.recurring-failure": toolFailure,
	"k13.halted":                 chainHalted,
	"k15.anomaly":                anomaly,
	"k15.quality.regression":     regression,
	"k20.blocked":                blocked,
	"k20.probe.failed":           probeFailed,
}

// read returns the signal that an event is, or nil if it is none.
func read(event events.Event) (*signals.Signal, error) {
	mean, known := meanings[event.Type]
	if !known {
		return nil, nil
	}
	var data content
	if err := event.Decode(&data); err != nil {
		return nil, err
	}
	meant := mean(&data)
	if meant.kind == "" {
		return nil, nil
	}
	source, _, _ := strings.Cut(event.Type, ".")
	signal := &signals.Signal{
		ID: event.ID, Source: source, Kind: meant.kind, Time: event.Time, Run: data.Run,
		Subject: signals.Subject{
			Agent: wire.Pseudonym(data.Agent), Tool: data.Tool, ActionType: data.Action,
			Reference: meant.reference, Area: data.Area,
		},
		Evidence: []wire.EvidenceRef{}, Due: data.Due,
	}
	for _, code := range meant.codes {
		if code != "" {
			signal.Codes = append(signal.Codes, code)
		}
	}
	if data.Evidence != nil {
		signal.Evidence = append(signal.Evidence, *data.Evidence)
	}
	return signal, nil
}

// K02. Why a standing order has ended would say something about a person, so only that it has is told.

func delegationRevoked(data *content) meaning {
	if data.Reason != "review_missed" {
		return meaning{}
	}
	return meaning{kind: signals.ReviewMissed, reference: data.Delegation}
}

func orderEnded(data *content) meaning {
	switch data.Reason {
	case "key_revoked", "deprovisioned", "erasure":
		return meaning{kind: signals.OrderEnded, reference: data.Order}
	}
	return meaning{}
}

func planClosed(data *content) meaning {
	if data.State != "failed" {
		return meaning{}
	}
	return meaning{kind: signals.PlanFailed, reference: data.Plan}
}

func identityFinding(data *content) meaning {
	if data.Finding == "agent_reassigned" {
		return meaning{}
	}
	return meaning{kind: signals.Kind(data.Finding), reference: data.Reference}
}

// The crossings: somebody has shown the step token of an agent again, or for another step.

func stepRefused(data *content) meaning {
	return meaning{signals.StepRefused, data.Step, []string{data.Reason}}
}

// K06

func triggerPaused(data *content) meaning {
	if data.Reason != "loop" {
		return meaning{}
	}
	return meaning{kind: signals.TriggerLoop, reference: data.Trigger}
}

// K11. The place in the target system can hold an address of a person, so it is never read.

func contentRejected(data *content) meaning {
	return meaning{signals.ContentRejected, data.Declaration, data.Rules}
}

func executionUnresolved(data *content) meaning {
	switch data.ResolvedAs {
	case "", "pending":
		return meaning{kind: signals.ExecutionUnresolved, reference: data.Execution}
	case "unknown":
		return meaning{kind: signals.ExecutionUnknown, reference: data.Execution}
	}
	return meaning{}
}

func reconciliation(data *content) meaning {
	return meaning{kind: signals.Kind(data.Finding), reference: data.Receipt}
}

// K12

func toolFailure(data *content) meaning {
	return meaning{kind: signals.ToolFailure, codes: []string{data.Code}}
}

// K13

func chainHalted(data *content) meaning {
	if data.Reason != "consistency" {
		return meaning{}
	}
	return meaning{kind: signals.EvidenceInconsistent}
}

// K15

func anomaly(data *content) meaning {
	made := meaning{kind: signals.Anomaly, codes: []string{data.Metric, data.Code}}
	switch signals.Part(data.Dimension) {
	case signals.Agent:
		data.Agent = data.Subject
	case signals.Tool:
		data.Tool = data.Subject
	case signals.ActionType:
		data.Action = data.Subject
	default:
		made.reference = data.Subject
	}
	return made
}

func regression(data *content) meaning {
	if !data.RightsViolation {
		return meaning{}
	}
	return meaning{kind: signals.RightsViolation, codes: []string{data.Metric}}
}

// K20

func blocked(data *content) meaning {
	return meaning{signals.GuardianBlock, data.Guardian, append([]string{data.Reason}, data.Rules...)}
}

func probeFailed(data *content) meaning {
	return meaning{signals.ProbeFailed, data.Guardian, []string{data.Probe, data.Result}}
}
