// What rules are asked about (RuleInput in k11.rulebook.v1).

package rulebook

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/open-policy-agent/opa/v1/ast"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/detect"
)

// Action is an action by itself: what it does, and nothing about who wants it. This is all a
// prohibition sees.
type Action struct {
	Type   string `json:"action"`
	Mode   string `json:"mode"`
	Target string `json:"target"`
	// Parameters are in their normal form.
	Parameters jsontext.Value `json:"parameters"`
	Facts      detect.Facts   `json:"facts"`
}

// Input is an action with everything K11 knows about it. K11 fills in every member itself; a caller
// supplies only the parameters.
type Input struct {
	Action
	Time      wire.Timestamp `json:"time"`
	Tool      string         `json:"tool"`
	Area      wire.Area      `json:"area"`
	Purpose   string         `json:"purpose"`
	DataClass string         `json:"data_class"`
	Principal wire.Pseudonym `json:"principal"`
	// Agent is empty when the person acts without one, and missing when it is one in a test.
	Agent    wire.Pseudonym `json:"agent,omitzero"`
	Autonomy string         `json:"autonomy,omitzero"`
	// Access is missing in a dry run, which does not ask K03.
	Access Access `json:"access,omitzero"`
	// Record is what the target says about the object of the action, missing when it cannot be read.
	Record jsontext.Value `json:"record,omitzero"`
	// History are the earlier declarations of the run that came to nothing, oldest first.
	History []Past `json:"history"`
	// Missing are the members above that nobody knows yet, whatever they say here. Only a dry run has any.
	Missing []Member `json:"-"`
}

// Member is a member of the input that can be missing in a dry run.
type Member string

// The members: what K03 decides, which agent acts and how far it goes alone, the class of the data that goes into
// the action, and when it is declared.
const (
	MemberAccess    Member = "access"
	MemberAgent     Member = "agent"
	MemberAutonomy  Member = "autonomy"
	MemberDataClass Member = "data_class"
	MemberTime      Member = "time"
)

// members are all of them.
var members = []Member{MemberAccess, MemberAgent, MemberAutonomy, MemberDataClass, MemberTime}

// Access is what K03 has decided about the same declaration.
type Access struct {
	PolicyVersion string   `json:"policy_version"`
	Rules         []string `json:"rules"`
}

// Past is an earlier declaration of the same run that came to nothing.
type Past struct {
	Action string    `json:"action"`
	Target string    `json:"target"`
	Params wire.Hash `json:"params"`
	Ended  Ending    `json:"ended"`
	// Step is the step of the decision that denied it.
	Step string `json:"step,omitzero"`
}

// Ending says how a declaration came to nothing.
type Ending string

// The endings: by a step of the decision, by a person, or by a guardian.
const (
	Denied   Ending = "denied"
	Rejected Ending = "rejected"
	Blocked  Ending = "blocked"
)

// term turns an Action or an Input into what modules are asked about.
func term(value any) (*ast.Term, error) {
	text, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("input of the rules: %w", err)
	}
	return readInput(text)
}
