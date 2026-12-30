// Package decision answers whether the person behind a call may do something, in a fixed order of
// checks (K03 LLD 3). The steps before the policies are code: no policy set can switch them off. A
// failing dependency is an error and never a denial, and nothing is answered before its evidence is
// written.
package decision

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// Question is what a caller wants to know: one action on one or many resources. Who asks for whom
// comes from the call, never from the question.
type Question struct {
	Action string
	// Batch marks a question about many resources; its answer has one entry in the evidence.
	Batch     bool
	Resources []Resource
	// DataClass is the highest class of the inputs. If it is empty, that of the resource counts.
	DataClass    string
	ActionType   string
	Channel      string
	AmountCents  *int64
	SecondPerson *bool
	Session      *policy.Session
}

// Resource is what the caller says about a resource (K03 LLD 4.1).
type Resource struct {
	Type       string
	ID         string
	Attributes map[string]any
}

// Step is a step of the fixed order.
type Step int

// The steps that can end a decision with a denial. Step 2, a halt, and step 7, the evidence, end it
// with an error.
const (
	StepContext    Step = 1
	StepPrincipal  Step = 3
	StepDelegation Step = 4
	StepAdmission  Step = 5
	StepPolicies   Step = 6
)

// Reason says why a question was denied: a closed list (K03 LLD 3.4).
type Reason string

// The reasons that exist without agents and without a registry.
const (
	PurposeUnknown      Reason = "purpose_unknown"
	ActionUnknown       Reason = "action_unknown"
	ActionNotApplicable Reason = "action_not_applicable"
	PrincipalUnknown    Reason = "principal_unknown"
	PrincipalInactive   Reason = "principal_inactive"
	PrincipalRevoked    Reason = "principal_revoked"
	RequesterNotFront   Reason = "requester_not_front"
	AgentsClosed        Reason = "agents_closed"
	AdmissionClosed     Reason = "admission_closed"
	RuleForbids         Reason = "rule_forbids"
	NoPermit            Reason = "no_permit"
	RuleError           Reason = "rule_error"
)

// Finding is the result for one resource. Its zero value is no result yet; it counts as a denial.
type Finding struct {
	Allowed bool
	// Step and Reason belong to a denial.
	Step   Step
	Reason Reason
	// Rules are the rules that determined the result, in alphabetical order.
	Rules []string
}

// Decision is the answer to a question.
type Decision struct {
	ID       wire.ID
	Question Question
	// Findings has one finding per resource, in the order of the question.
	Findings []Finding
	// PolicyVersion names the rules in force.
	PolicyVersion string
	// Delegation is that of the token, if it has one.
	Delegation wire.ID
	// ReusableUntil is until when the caller may use an allow again; zero for never.
	ReusableUntil time.Time
	Evidence      wire.EvidenceRef
}

// Common returns the finding of every resource when a step before the policies denied all of them
// for the same reason.
func (d Decision) Common() (Finding, bool) {
	first := d.Findings[0]
	for _, each := range d.Findings {
		if each.Allowed || each.Step >= StepPolicies || each.Step != first.Step || each.Reason != first.Reason {
			return Finding{}, false
		}
	}
	return first, true
}

// Misunderstood says which part of a question K03 does not understand. It never decides then: the
// part could be the one that restricts.
type Misunderstood struct {
	// Resource is the place in the question.
	Resource int
	Reason   string
}

// Error implements error.
func (m *Misunderstood) Error() string {
	return m.Reason
}
