// Package expressions reads and evaluates the expressions in definitions of workflows. They are written in
// the Common Expression Language (K07-D3). Whatever an expression can read is declared with its type, so
// that a mistake is found before a run starts and not in the middle of it.
package expressions

import (
	"fmt"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
)

// The names under which an expression finds something.
const (
	// Inputs is what the run was started with.
	Inputs = "inputs"
	// Steps has what each step has left behind.
	Steps = "steps"
	// Event is the data of the event that a wait looks at.
	Event = "event"
)

// Kind is what a value is.
type Kind int

// The kinds of values.
const (
	Text Kind = iota + 1
	Whole
	Number
	Truth
	// FreeText is a text in which somebody has written what they liked. Only words for an agent read it
	// (K07 LLD 4).
	FreeText
)

// Object is what an expression sees under one name.
type Object struct {
	// Path is how an expression names it, e.g. steps.extract.output.
	Path    string
	Members map[string]Member
}

// Member is a value or an object in an object.
type Member struct {
	Kind   Kind
	Object *Object
	// Maybe says that a run may be without it. An expression has to ask has(…) before it reads it.
	Maybe bool
}

// freeText is the type of a text that an expression must not read. No operation of the language takes it.
var freeText = cel.OpaqueType("free text")

// language is the common language with nothing to read.
var language = func() *cel.Env {
	made, err := cel.NewEnv(cel.CrossTypeNumericComparisons(true))
	if err != nil {
		panic(fmt.Sprintf("expressions: %v", err))
	}
	return made
}()

// Scope is what the expressions of one step can read.
type Scope struct {
	language *cel.Env
	declared *declared
}

// NewScope returns the scope of a step that sees inputs and what earlier steps have left behind. Free
// text can be read only in words for an agent.
func NewScope(inputs, steps *Object) *Scope {
	known := &declared{Provider: language.CELTypeProvider(), objects: map[string]*Object{}}
	made, err := language.Extend(cel.CustomTypeProvider(known),
		cel.Variable(Inputs, known.declare(inputs)), cel.Variable(Steps, known.declare(steps)))
	if err != nil {
		panic(fmt.Sprintf("expressions about a run: %v", err))
	}
	return &Scope{language: made, declared: known}
}

// WithEvent returns a scope that also sees the data of an event. Nobody has described them.
func (s *Scope) WithEvent() *Scope {
	made, err := s.language.Extend(cel.Variable(Event, cel.MapType(cel.StringType, cel.DynType)))
	if err != nil {
		panic(fmt.Sprintf("expressions about an event: %v", err))
	}
	return &Scope{language: made, declared: s.declared}
}

// ForAgent returns a scope in which free text is a text like any other. What an agent gets carries the
// flags of everything that was read for it.
func (s *Scope) ForAgent() *Scope {
	open := &declared{Provider: s.declared.Provider, objects: s.declared.objects, open: true}
	made, err := s.language.Extend(cel.CustomTypeProvider(open))
	if err != nil {
		panic(fmt.Sprintf("expressions for an agent: %v", err))
	}
	return &Scope{language: made, declared: open}
}

// declared knows the objects of a scope beside the types of the language.
type declared struct {
	types.Provider
	objects map[string]*Object
	// open says that free text can be read.
	open bool
}

// declare makes an object and all objects in it known, and returns its type. The name of a type is one
// that no expression can write, so that it never stands for a value.
func (d *declared) declare(object *Object) *types.Type {
	d.objects[typeName(object)] = object
	for _, member := range object.Members {
		if member.Object != nil {
			d.declare(member.Object)
		}
	}
	return cel.ObjectType(typeName(object))
}

// typeName is what the errors of the language call an object.
func typeName(object *Object) string { return "object " + object.Path }

// typeOf returns the type of a member.
func (d *declared) typeOf(member Member) *types.Type {
	switch member.Kind {
	case Whole:
		return cel.IntType
	case Number:
		return cel.DoubleType
	case Truth:
		return cel.BoolType
	case FreeText:
		if !d.open {
			return freeText
		}
	}
	if member.Object != nil {
		return cel.ObjectType(typeName(member.Object))
	}
	return cel.StringType
}

// FindStructType implements types.Provider.
func (d *declared) FindStructType(name string) (*types.Type, bool) {
	if _, known := d.objects[name]; known {
		return types.NewTypeTypeWithParam(cel.ObjectType(name)), true
	}
	return d.Provider.FindStructType(name)
}

// FindStructFieldNames implements types.Provider.
func (d *declared) FindStructFieldNames(name string) ([]string, bool) {
	object, known := d.objects[name]
	if !known {
		return d.Provider.FindStructFieldNames(name)
	}
	members := make([]string, 0, len(object.Members))
	for member := range object.Members {
		members = append(members, member)
	}
	return members, true
}

// FindStructFieldType implements types.Provider. The values are maps, which the language reads by itself.
func (d *declared) FindStructFieldType(name, field string) (*types.FieldType, bool) {
	object, known := d.objects[name]
	if !known {
		return d.Provider.FindStructFieldType(name, field)
	}
	member, known := object.Members[field]
	if !known {
		return nil, false
	}
	return &types.FieldType{Type: d.typeOf(member)}, true
}
