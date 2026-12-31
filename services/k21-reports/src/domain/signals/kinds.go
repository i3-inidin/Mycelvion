// Package signals has what can reach K21 about agents, tools and the platform, and in which incident it
// belongs (K21 LLD 1 and 2). It reads and writes nothing.
package signals

import "slices"

// Kind is what was noticed.
type Kind string

// The kinds of K21 LLD 1.
const (
	ActionWithoutReceipt     Kind = "action_without_receipt"
	ContentMismatch          Kind = "content_mismatch"
	ActionAfterBlock         Kind = "action_after_block"
	ReceiptWithoutAction     Kind = "receipt_without_action"
	ProbeFailed              Kind = "probe_failed"
	GuardianBlock            Kind = "guardian_block"
	ContentRejected          Kind = "content_rejected"
	ExecutionUnresolved      Kind = "execution_unresolved"
	ExecutionUnknown         Kind = "execution_unknown"
	PlanFailed               Kind = "plan_failed"
	PlanRefused              Kind = "plan_refused"
	StepRefused              Kind = "step_refused"
	OrderEnded               Kind = "order_ended"
	ReviewMissed             Kind = "review_missed"
	AgentOrphaned            Kind = "agent_orphaned"
	AgentGraceEnded          Kind = "agent_grace_ended"
	TrustAnchorChanged       Kind = "trust_anchor_changed"
	MappedGroupMissing       Kind = "mapped_group_missing"
	StandingOrdersScopeDrift Kind = "standing_orders_scope_drift"
	TriggerLoop              Kind = "trigger_loop"
	ToolFailure              Kind = "tool_failure"
	EvidenceInconsistent     Kind = "evidence_inconsistent"
	Anomaly                  Kind = "anomaly"
	RightsViolation          Kind = "rights_violation"
	ObligationMissed         Kind = "obligation_missed"
	ConsequenceFailed        Kind = "consequence_failed"
	Reported                 Kind = "reported"
)

// Own is the source of what K21 noticed itself and of what people report.
const Own = "k21"

// Part is what a signal can name and K14 can halt.
type Part string

// The parts, with the names of the scopes of a halt.
const (
	Agent      Part = "agent"
	Tool       Part = "tool"
	ActionType Part = "action_type"
)

// origin says from which component the signals of a kind come and what they can name. The source is empty
// when several components notice the same. The first part that a signal names is the one it is about: it
// chooses the incident and who answers for it.
type origin struct {
	source string
	parts  []Part
}

// origins has every kind.
var origins = map[Kind]origin{
	ActionWithoutReceipt:     {"k11", []Part{Tool, ActionType}},
	ContentMismatch:          {"k11", []Part{Tool, ActionType}},
	ActionAfterBlock:         {"k11", []Part{Tool, ActionType}},
	ReceiptWithoutAction:     {"k11", []Part{Tool, ActionType}},
	ContentRejected:          {"k11", []Part{Agent, ActionType}},
	ExecutionUnresolved:      {"k11", []Part{Tool, Agent, ActionType}},
	ExecutionUnknown:         {"k11", []Part{Tool, Agent, ActionType}},
	ProbeFailed:              {"k20", []Part{Tool, ActionType}},
	GuardianBlock:            {"k20", []Part{Agent, ActionType}},
	PlanFailed:               {"k02", []Part{Agent}},
	PlanRefused:              {"k02", []Part{Agent}},
	StepRefused:              {"", []Part{Agent}},
	OrderEnded:               {"k02", []Part{Agent}},
	ReviewMissed:             {"k02", []Part{Agent}},
	AgentOrphaned:            {"k02", []Part{Agent}},
	AgentGraceEnded:          {"k02", []Part{Agent}},
	TrustAnchorChanged:       {"k02", nil},
	MappedGroupMissing:       {"k02", nil},
	StandingOrdersScopeDrift: {"k02", nil},
	TriggerLoop:              {"k06", []Part{Agent}},
	ToolFailure:              {"k12", []Part{Tool}},
	EvidenceInconsistent:     {"k13", nil},
	Anomaly:                  {"k15", []Part{Agent, Tool, ActionType}},
	RightsViolation:          {"k15", nil},
	ObligationMissed:         {Own, []Part{Agent, Tool}},
	ConsequenceFailed:        {Own, []Part{Agent, Tool, ActionType}},
	Reported:                 {Own, []Part{Agent, Tool}},
}

// Known reports whether signals of a kind exist.
func (k Kind) Known() bool {
	_, known := origins[k]
	return known
}

// Source returns the component from which signals of a kind come, or nothing if it can be one of several.
func (k Kind) Source() string { return origins[k].source }

// Names reports whether signals of a kind can name a part.
func (k Kind) Names(part Part) bool { return slices.Contains(origins[k].parts, part) }
