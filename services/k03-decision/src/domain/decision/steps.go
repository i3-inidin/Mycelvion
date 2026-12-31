// The fixed order of steps (K03 LLD 3.1).

package decision

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Step is a step of the fixed order.
type Step int

// The steps. A halt and missing evidence end a decision with an error, every other step with a denial.
const (
	StepContext Step = iota + 1
	StepHalt
	StepPrincipal
	StepDelegation
	StepAdmission
	StepPolicies
	StepEvidence
)

// Steps are all steps in their order.
var Steps = []Step{
	StepContext, StepHalt, StepPrincipal, StepDelegation, StepAdmission, StepPolicies, StepEvidence,
}

// names are the names of the steps in the contract.
var names = map[Step]string{
	StepContext: "context", StepHalt: "halt", StepPrincipal: "principal", StepDelegation: "delegation",
	StepAdmission: "admission", StepPolicies: "policies", StepEvidence: "evidence",
}

// String returns the name of a step in the contract.
func (s Step) String() string {
	return names[s]
}

// ByAgent reports whether an agent acts for a principal. Behind a service account there is always one, so
// its absence is something to find out.
func ByAgent(principal, acting wire.Pseudonym) bool {
	return acting.IsAgent() || principal.IsServiceAccount()
}

// Applies reports whether a step looks at a question about an action.
func (s Step) Applies(action string, byAgent bool) bool {
	switch s {
	case StepHalt:
		// Ordering a halt and ending one need no state: without this exception nobody could end a halt.
		return action != "halt.order" && action != "halt.release"
	case StepDelegation:
		return byAgent
	case StepAdmission:
		return byAgent || action == modelUse
	}
	return true
}
