// Values for JSON schemas. A value is built from all schemas that apply to it at the same time and
// checked wherever there is a choice, so that the choices of the schema language need no knowledge
// about each other.

package sample

import (
	"encoding/json"
	"math/big"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	// maxDepth ends the way into a schema that contains itself.
	maxDepth = 40
	// decimals is how exact a number is written.
	decimals = 6
)

// parts are the schemas that apply to one value at the same time.
type parts []*jsonschema.Schema

// maker builds values. Another variant gives another value where the schema leaves a choice; lists
// whose items must differ need that.
type maker struct {
	variant, depth int
}

// expand adds every schema the parts refer to.
func (p parts) expand() parts {
	var all parts
	for _, part := range p {
		if part == nil || slices.Contains(all, part) {
			continue
		}
		all = append(all, part)
		if part.Ref != nil {
			all = append(all, parts{part.Ref}.expand()...)
		}
		all = append(all, parts(part.AllOf).expand()...)
	}
	return all
}

// accept reports whether a value matches all parts.
func (p parts) accept(value any) bool {
	return !slices.ContainsFunc(p, func(part *jsonschema.Schema) bool { return part.Validate(value) != nil })
}

// build makes a value; whether it matches in the end is checked by the caller.
func (m maker) build(applied parts) any {
	if m.depth++; m.depth > maxDepth {
		return nil
	}
	all := applied.expand()
	if m.variant == 0 {
		for _, part := range all {
			if index := slices.IndexFunc(part.Examples, all.accept); index >= 0 {
				return part.Examples[index]
			}
		}
	}
	if value, fixed := m.fixed(all); fixed {
		return value
	}
	made := m.plain(all)
	for index, part := range all {
		if all.accept(made) {
			break
		}
		for _, choice := range choices(part) {
			if candidate := m.build(all.with(index, choice)); all.accept(candidate) {
				return candidate
			}
		}
	}
	return made
}

// choices returns the schemas of which one or more may apply besides the part itself.
func choices(part *jsonschema.Schema) parts {
	possible := append(slices.Clone(parts(part.OneOf)), part.AnyOf...)
	for _, branch := range []*jsonschema.Schema{part.Then, part.Else} {
		if branch != nil {
			possible = append(possible, branch)
		}
	}
	return possible
}

// with returns the parts with one choice made for the part at an index.
func (p parts) with(index int, choice *jsonschema.Schema) parts {
	decided := *p[index]
	decided.OneOf, decided.AnyOf, decided.If, decided.Then, decided.Else = nil, nil, nil, nil, nil
	decided.Ref, decided.AllOf = nil, nil
	chosen := slices.Clone(p)
	chosen[index] = &decided
	return append(chosen, choice)
}

// fixed returns a value from a list of the schema, if there is one.
func (m maker) fixed(all parts) (any, bool) {
	for _, part := range all {
		if part.Const != nil {
			return *part.Const, true
		}
	}
	for _, part := range all {
		if part.Enum == nil {
			continue
		}
		var allowed []any
		for _, value := range part.Enum.Values {
			if all.accept(value) {
				allowed = append(allowed, value)
			}
		}
		if len(allowed) == 0 {
			return part.Enum.Values[0], true
		}
		return allowed[min(m.variant, len(allowed)-1)], true
	}
	return nil, false
}

// plain makes a value from the keywords for its type.
func (m maker) plain(all parts) any {
	switch all.kind() {
	case "object":
		return m.object(all)
	case "array":
		return m.list(all)
	case "integer", "number":
		return m.number(all)
	case "boolean":
		return m.variant%2 == 0
	case "null":
		return nil
	}
	return m.text(all)
}

// kind returns the type of the value; null only when nothing else is allowed.
func (p parts) kind() string {
	for _, part := range p {
		if part.Types == nil {
			continue
		}
		names := slices.DeleteFunc(part.Types.ToStrings(), func(name string) bool { return name == "null" })
		if len(names) == 0 {
			return "null"
		}
		return names[0]
	}
	for _, part := range p {
		switch {
		case part.Properties != nil || part.Required != nil || part.MinProperties != nil:
			return "object"
		case part.Items2020 != nil || part.PrefixItems != nil || part.MinItems != nil:
			return "array"
		case part.Minimum != nil || part.Maximum != nil:
			return "number"
		}
	}
	return "string"
}

// object makes an object with its required members, and as many others as it must have.
func (m maker) object(all parts) any {
	made := map[string]any{}
	atLeast := 0
	var optional []string
	for _, part := range all {
		for _, name := range part.Required {
			made[name] = m.build(all.member(name))
		}
		if part.MinProperties != nil {
			atLeast = max(atLeast, *part.MinProperties)
		}
		for name := range part.Properties {
			optional = append(optional, name)
		}
	}
	slices.Sort(optional)
	for index := 0; len(made) < atLeast && index < len(optional); index++ {
		made[optional[index]] = m.build(all.member(optional[index]))
	}
	for variant := range atLeast - len(made) {
		name, _ := maker{variant: variant, depth: m.depth}.build(all.names()).(string)
		made[name] = m.build(all.member(name))
	}
	return made
}

// member returns the schemas for a member of an object.
func (p parts) member(name string) parts {
	var found, others parts
	for _, part := range p {
		if schema, known := part.Properties[name]; known {
			found = append(found, schema)
			continue
		}
		if schema, isSchema := part.AdditionalProperties.(*jsonschema.Schema); isSchema {
			others = append(others, schema)
		}
	}
	if len(found) == 0 {
		return others
	}
	return found
}

// names returns the schemas for the names of members.
func (p parts) names() parts {
	var found parts
	for _, part := range p {
		if part.PropertyNames != nil {
			found = append(found, part.PropertyNames)
		}
	}
	return found
}

// list makes a list with as many items as it must have.
func (m maker) list(all parts) any {
	count, unique := 0, false
	for _, part := range all {
		if part.MinItems != nil {
			count = max(count, *part.MinItems)
		}
		if part.Contains != nil {
			count = max(count, 1)
		}
		unique = unique || part.UniqueItems
	}
	made := make([]any, count)
	for index := range made {
		each := m
		if unique {
			each.variant = index
		}
		made[index] = each.build(all.item(index))
	}
	return made
}

// item returns the schemas for an item of a list.
func (p parts) item(index int) parts {
	var found parts
	for _, part := range p {
		switch {
		case index < len(part.PrefixItems):
			found = append(found, part.PrefixItems[index])
		case part.Items2020 != nil:
			found = append(found, part.Items2020)
		}
		if part.Contains != nil {
			found = append(found, part.Contains)
		}
	}
	return found
}

// number makes a number between the bounds.
func (m maker) number(all parts) any {
	step := big.NewRat(int64(m.variant), 1)
	candidates := []*big.Rat{new(big.Rat), big.NewRat(1, 1), big.NewRat(1, 2)}
	for _, part := range all {
		for _, bound := range []*big.Rat{
			part.Minimum, part.ExclusiveMinimum, part.Maximum, part.ExclusiveMaximum, part.MultipleOf,
		} {
			if bound != nil {
				after := new(big.Rat).Add(bound, big.NewRat(1, 1))
				candidates = append(candidates, bound, after)
			}
		}
	}
	for _, candidate := range candidates {
		written := new(big.Rat).Add(candidate, step).FloatString(decimals)
		value := json.Number(strings.TrimRight(strings.TrimRight(written, "0"), "."))
		if all.accept(value) {
			return value
		}
	}
	return json.Number("0")
}
