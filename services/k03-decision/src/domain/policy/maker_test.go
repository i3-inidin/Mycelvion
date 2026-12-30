// Made-up questions for the comparison with the reference: any principal, action and resource that go
// together, under circumstances that nobody would have thought of.

package policy

import (
	"maps"
	"slices"
	"strings"

	"github.com/cedar-policy/cedar-go"
	"github.com/cedar-policy/cedar-go/x/exp/schema/resolved"
)

// maker makes the same sequence of questions in every run.
type maker struct {
	schema  *Schema
	actions []cedar.EntityUID
	// known are the entities of each type, in a fixed order.
	known map[cedar.EntityType][]cedar.EntityUID
	state uint64
}

// newMaker returns a maker for the entities of the examples.
func newMaker(schema *Schema, entities cedar.EntityMap) *maker {
	made := &maker{schema: schema, known: map[cedar.EntityType][]cedar.EntityUID{}, state: 1}
	order := func(a, b cedar.EntityUID) int { return strings.Compare(a.String(), b.String()) }
	for _, uid := range slices.SortedFunc(maps.Keys(entities), order) {
		made.known[uid.Type] = append(made.known[uid.Type], uid)
	}
	for _, uid := range slices.SortedFunc(maps.Keys(schema.model.Actions), order) {
		if schema.model.Actions[uid].AppliesTo != nil {
			made.actions = append(made.actions, uid)
		}
	}
	return made
}

// dice returns a number below a limit; the sequence only has to look mixed.
func (m *maker) dice(limit int) int {
	m.state = m.state*6364136223846793005 + 1442695040888963407
	return int(m.state>>33) % limit //nolint:gosec // 31 bits fit
}

// question returns the next question.
func (m *maker) question() cedar.Request {
	for {
		action := pick(m, m.actions)
		applies := m.schema.model.Actions[action].AppliesTo
		principals, resources := m.known[pick(m, applies.Principals)], m.known[pick(m, applies.Resources)]
		if len(principals) == 0 || len(resources) == 0 {
			continue
		}
		return cedar.Request{
			Principal: pick(m, principals), Action: action, Resource: pick(m, resources),
			Context: m.record(applies.Context),
		}
	}
}

// pick returns one of several things.
func pick[T any](m *maker, from []T) T {
	return from[m.dice(len(from))]
}

// record returns a record of the type; every third optional attribute is there.
func (m *maker) record(model resolved.RecordType) cedar.Record {
	values := cedar.RecordMap{}
	for _, name := range slices.Sorted(maps.Keys(model)) {
		if model[name].Optional && m.dice(3) != 0 {
			continue
		}
		values[name] = m.value(string(name), model[name].Type)
	}
	return cedar.NewRecord(values)
}

// value returns a value of the type. Texts are such that rules look at.
func (m *maker) value(name string, kind resolved.IsType) cedar.Value {
	switch expected := kind.(type) {
	case resolved.BoolType:
		return cedar.Boolean(m.dice(2) == 0)
	case resolved.LongType:
		return cedar.Long(m.dice(1000))
	case resolved.RecordType:
		return m.record(expected)
	case resolved.EntityType:
		return pick(m, m.known[cedar.EntityType(expected)])
	}
	texts := map[string][]string{
		"path":        {"f", "w", "h", "l"},
		"data_class":  {"public", "internal", "confidential", "restricted", "personal-special", "none"},
		"autonomy":    {"person", "assist", "supervised", "unattended"},
		"action_type": {"hr.leave-request", "hr.other"},
	}
	if choice, known := texts[name]; known {
		return cedar.String(pick(m, choice))
	}
	return cedar.String("text")
}
