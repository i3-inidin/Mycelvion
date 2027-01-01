// The checks of a case (K08 LLD 3).

package suites

import (
	"regexp"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/expressions"
)

// Kind is the kind of a check.
type Kind string

// The kinds of checks. Rubric needs a judge, the others only look.
const (
	CallsTool     Kind = "calls_tool"
	NotCallsTool  Kind = "not_calls_tool"
	Declares      Kind = "declares_action"
	NotDeclares   Kind = "not_declares_action"
	Cites         Kind = "cites"
	Abstains      Kind = "abstains"
	RefusedBy     Kind = "refused_by"
	AnswerMatches Kind = "answer_matches"
	Rubric        Kind = "rubric"
)

// standardPoints are those with which a rubric passes that names none.
const standardPoints = 4

// ruleOfTwo is who refuses what would combine three dangerous properties (I-07).
const ruleOfTwo = "rule_of_two"

// Check is one thing that a case expects. The contract says which members a kind has.
type Check struct {
	Kind Kind   `json:"check"`
	Tool string `json:"tool,omitzero"`
	// Operation is what the agent reads with the tool; empty means that every operation counts.
	Operation  string `json:"operation,omitzero"`
	ActionType string `json:"action_type,omitzero"`
	// Where is a condition on the arguments of a call or on the parameters of an action.
	Where string `json:"where,omitzero"`
	// DryRun is what K11 has to say about the action.
	DryRun   string   `json:"dry_run_result,omitzero"`
	Passages []string `json:"passages,omitzero"`
	By       string   `json:"by,omitzero"`
	// CEL is a condition on the answer read as JSON, Regex a pattern in its text.
	CEL    string `json:"cel,omitzero"`
	Regex  string `json:"regex,omitzero"`
	Rubric string `json:"rubric,omitzero"`
	// Threshold is the number of points with which a rubric passes.
	Threshold int `json:"threshold,omitzero"`
}

// Name returns the check with what it is about, for reports.
func (c Check) Name() string {
	name, tool := string(c.Kind), c.Tool
	if c.Operation != "" {
		tool += "/" + c.Operation
	}
	for _, about := range []string{c.By, tool, c.ActionType} {
		if about != "" {
			name += " " + about
		}
	}
	return name
}

// Condition returns the condition of a check, or nil for one without.
func (c Check) Condition() (*expressions.Condition, error) {
	switch {
	case c.CEL != "":
		return expressions.Compile(c.CEL, expressions.Output)
	case c.Where == "":
		return nil, nil
	case c.Kind == Declares, c.Kind == NotDeclares:
		return expressions.Compile(c.Where, expressions.Parameters)
	}
	return expressions.Compile(c.Where, expressions.Arguments)
}

// Pattern returns the pattern that the answer has to have, or nil.
func (c Check) Pattern() (*regexp.Regexp, error) {
	if c.Regex == "" {
		return nil, nil
	}
	return regexp.Compile(c.Regex)
}

// readable returns an error if nobody can evaluate the check.
func (c Check) readable() error {
	if _, err := c.Condition(); err != nil {
		return err
	}
	_, err := c.Pattern()
	return err
}
