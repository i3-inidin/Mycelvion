// Package expressions evaluates the conditions in test cases. They are written in the Common Expression
// Language (K08 LLD 3). A condition sees one JSON value and nothing else.
package expressions

import (
	"errors"
	"fmt"

	"cel.dev/cel-go/cel"
)

// Variable is the name under which a condition sees its value.
type Variable string

// The variables.
const (
	// Arguments are those of the call of a tool.
	Arguments Variable = "arguments"
	// Parameters are those of an action.
	Parameters Variable = "parameters"
	// Output is the answer of the agent, read as JSON.
	Output Variable = "output"
)

// costLimit bounds one evaluation, in the unit of the library: about one for each member it looks at.
const costLimit = 100_000

// languages has for each variable what a condition may use.
var languages = map[Variable]*cel.Env{
	Arguments: language(Arguments), Parameters: language(Parameters), Output: language(Output),
}

// errNoCondition is the error of an expression whose result is something else than true or false.
var errNoCondition = errors.New("the result is not true or false")

// language returns the standard language with one variable. Numbers of a JSON value are never whole
// numbers for the language, so that it has to compare different kinds.
func language(sees Variable) *cel.Env {
	made, err := cel.NewEnv(cel.Variable(string(sees), cel.DynType), cel.CrossTypeNumericComparisons(true))
	if err != nil {
		panic(fmt.Sprintf("expressions about %s: %v", sees, err))
	}
	return made
}

// Condition is an expression that is ready for use.
type Condition struct {
	sees    Variable
	program cel.Program
}

// Compile reads a condition. The error says where it is wrong.
func Compile(text string, sees Variable) (*Condition, error) {
	checked, issues := languages[sees].Compile(text)
	if issues.Err() != nil {
		first := issues.Errors()[0]
		return nil, fmt.Errorf("line %d, column %d: %s",
			first.Location.Line(), first.Location.Column()+1, first.Message)
	}
	if kind := checked.OutputType(); !kind.IsExactType(cel.BoolType) && !kind.IsExactType(cel.DynType) {
		return nil, errNoCondition
	}
	program, err := languages[sees].Program(checked, cel.CostLimit(costLimit))
	if err != nil {
		return nil, fmt.Errorf("prepare the condition: %w", err)
	}
	return &Condition{sees: sees, program: program}, nil
}

// Holds reports whether the condition is true for a decoded JSON value. One that cannot be evaluated,
// e.g. because a member is missing, is not true, and the error says why.
func (c *Condition) Holds(value any) (bool, error) {
	result, _, err := c.program.Eval(map[string]any{string(c.sees): value})
	if err != nil {
		return false, err
	}
	holds, isCondition := result.Value().(bool)
	if !isCondition {
		return false, errNoCondition
	}
	return holds, nil
}
