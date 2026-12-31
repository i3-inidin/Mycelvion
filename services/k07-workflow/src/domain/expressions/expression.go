// Expressions: what they give, and what they read for it.

package expressions

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// costLimit bounds one evaluation, in the unit of the library: about one for each member it looks at.
const costLimit = 100_000

// Result is what a step needs from an expression.
type Result string

// The results.
const (
	Condition  Result = "true or false"
	Words      Result = "a text"
	Single     Result = "a text, a number or a truth value"
	Parameters Result = "a map with texts as names"
)

// Values is what a run has under each name: inputs, steps and event.
type Values map[string]any

// Expression is one that is ready for use. It never changes.
type Expression struct {
	program cel.Program
	sources []Source
}

// Source is where an expression reads something.
type Source struct {
	// Name is inputs or the ID of a step.
	Name string
	// Free says that it reads free text there.
	Free bool
}

// Compile reads an expression. The error says to its author what is wrong.
func (s *Scope) Compile(text string, wanted Result) (*Expression, error) {
	checked, issues := s.language.Compile(text)
	if issues.Err() != nil {
		first := issues.Errors()[0]
		return nil, fmt.Errorf("line %d, column %d: %s",
			first.Location.Line(), first.Location.Column()+1, first.Message)
	}
	sources, err := s.declared.sources(checked.NativeRep())
	if err != nil {
		return nil, err
	}
	if !wanted.fits(checked.OutputType()) {
		return nil, fmt.Errorf("it gives %s, not %s", checked.OutputType(), wanted)
	}
	program, err := s.language.Program(checked, cel.CostLimit(costLimit))
	if err != nil {
		return nil, fmt.Errorf("prepare it: %w", err)
	}
	return &Expression{program: program, sources: sources}, nil
}

// fits reports whether a result has the type that is needed. The data of an event have no type before it
// comes, so a condition about them is checked once more when it is evaluated.
func (r Result) fits(given *types.Type) bool {
	switch r {
	case Condition:
		return given.IsExactType(cel.BoolType) || given.IsExactType(cel.DynType)
	case Words:
		return given.IsExactType(cel.StringType)
	case Single:
		return slices.ContainsFunc([]*types.Type{cel.StringType, cel.IntType, cel.DoubleType, cel.BoolType},
			given.IsExactType)
	}
	if given.Kind() != types.MapKind {
		return false
	}
	names := given.Parameters()[0]
	return names.IsExactType(cel.StringType) || names.IsExactType(cel.DynType)
}

// sources returns where an expression reads something. It refuses one that reads what it must not, or what a
// run may be without, unless it asks for it.
func (d *declared) sources(checked *ast.AST) ([]Source, error) {
	nodes := ast.MatchDescendants(ast.NavigateAST(checked), ast.AllMatcher())
	asked := map[string]bool{}
	for _, node := range nodes {
		if path, _, found := d.member(node); found && node.AsSelect().IsTestOnly() {
			asked[path] = true
		}
	}
	free := map[string]bool{}
	for _, node := range nodes {
		if object, known := d.objects[node.Type().TypeName()]; known && !leadsOn(node) {
			return nil, fmt.Errorf("%s has members; an expression reads one of them", object.Path)
		}
		path, member, found := d.member(node)
		if !found || node.AsSelect().IsTestOnly() {
			continue
		}
		if member.Maybe && !asked[path] {
			return nil, fmt.Errorf("a run may be without %s; ask has(%s) first", path, path)
		}
		if member.Kind == FreeText && !d.open {
			return nil, fmt.Errorf("%s is free text, which goes only to agents and to people", path)
		}
		name := source(path)
		free[name] = free[name] || member.Kind == FreeText
	}
	sources := make([]Source, 0, len(free))
	for _, name := range slices.Sorted(maps.Keys(free)) {
		sources = append(sources, Source{Name: name, Free: free[name]})
	}
	return sources, nil
}

// source returns the name of the source in which a path begins.
func source(path string) string {
	parts := strings.Split(path, ".")
	if parts[0] == Inputs {
		return Inputs
	}
	return parts[1]
}

// leadsOn reports whether an expression goes on from a node to one of its members.
func leadsOn(node ast.NavigableExpr) bool {
	next, found := node.Parent()
	return found && next.Kind() == ast.SelectKind
}

// member returns the declared member that a node of an expression names, and how it is written.
func (d *declared) member(node ast.NavigableExpr) (string, Member, bool) {
	if node.Kind() != ast.SelectKind {
		return "", Member{}, false
	}
	selected := node.AsSelect()
	from, isNode := selected.Operand().(ast.NavigableExpr)
	if !isNode {
		return "", Member{}, false
	}
	object, known := d.objects[from.Type().TypeName()]
	if !known {
		return "", Member{}, false
	}
	return object.Path + "." + selected.FieldName(), object.Members[selected.FieldName()], true
}

// Sources returns where the expression reads something, in alphabetical order.
func (e *Expression) Sources() []Source { return slices.Clone(e.sources) }

// errNoCondition is the error of a condition about an event that is neither true nor false.
var errNoCondition = errors.New("the result is not true or false")

// Holds reports whether a condition is true. One that cannot be evaluated is not true, and the error says
// why.
func (e *Expression) Holds(values Values) (bool, error) {
	result, err := e.evaluate(values)
	if err != nil {
		return false, err
	}
	holds, isCondition := result.(types.Bool)
	if !isCondition {
		return false, errNoCondition
	}
	return bool(holds), nil
}

// evaluate returns the result.
func (e *Expression) evaluate(values Values) (ref.Val, error) {
	result, _, err := e.program.Eval(map[string]any(values))
	if err != nil {
		return nil, err
	}
	return result, nil
}
