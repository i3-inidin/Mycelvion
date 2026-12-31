// What the steps can read: the way on which a run has come decides which results are there (K07 LLD 2.1).

package definition

import (
	"maps"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// The names of what a step leaves behind.
const (
	output  = "output"
	outcome = "outcome"
)

// handOver is what expressions see of the event k01.handover (contract k01.events.v1). The note comes from
// an agent, the rest that is free from somebody outside.
var handOver = map[string]expressions.Member{
	"conversation": {Kind: expressions.Text},
	"channel":      {Kind: expressions.Text},
	"front":        {Kind: expressions.Text},
	"level":        {Kind: expressions.Text},
	"reason":       {Kind: expressions.Text},
	"reference":    {Kind: expressions.FreeText, Maybe: true},
	"agent_note":   {Kind: expressions.FreeText, Maybe: true},
	"contact":      {Kind: expressions.FreeText, Maybe: true},
}

// past has the steps that have done their work when a run comes to a step: on every way there, or at least on
// one of them.
type past struct{ always, sometimes map[string]bool }

// past returns for every step what a run has behind it there. All ways lead forward, so whatever leads to a
// step has been looked at before the step itself.
func (d *Definition) past() []past {
	before := make([]past, len(d.Steps))
	before[0] = past{always: map[string]bool{}, sometimes: map[string]bool{}}
	for index, step := range d.Steps {
		for _, way := range step.ways() {
			if way.to == End {
				continue
			}
			after := before[index]
			if way.done {
				after = after.with(step.ID)
			}
			target := d.position[way.to]
			before[target] = before[target].or(after)
		}
	}
	return before
}

// with adds a step that has done its work.
func (p past) with(id string) past {
	more := past{always: maps.Clone(p.always), sometimes: maps.Clone(p.sometimes)}
	more.always[id], more.sometimes[id] = true, true
	return more
}

// or adds the past of a run that comes on another way.
func (p past) or(other past) past {
	if p.always == nil {
		return other
	}
	both := past{always: map[string]bool{}, sometimes: maps.Clone(p.sometimes)}
	for id := range p.always {
		if other.always[id] {
			both.always[id] = true
		}
	}
	maps.Copy(both.sometimes, other.sometimes)
	return both
}

// leads reports whether a run can come from one step to another.
func (d *Definition) leads(from, to string) bool {
	reached := map[string]bool{from: true}
	for _, step := range d.Steps[d.position[from]:] {
		if !reached[step.ID] {
			continue
		}
		for _, way := range step.ways() {
			reached[way.to] = true
		}
	}
	return reached[to] && to != from
}

// scope returns what the expressions of a step see.
func (d *Definition) scope(before past) *expressions.Scope {
	inputs := Object{Required: names(d.Inputs), Properties: d.Inputs}.seen(expressions.Inputs)
	if d.Trigger != nil {
		inputs.Members = handOver
	}
	steps := &expressions.Object{Path: expressions.Steps, Members: map[string]expressions.Member{}}
	for id := range before.sometimes {
		if left := d.results(id); len(left.Members) > 0 {
			steps.Members[id] = expressions.Member{Object: left, Maybe: !before.always[id]}
		}
	}
	return expressions.NewScope(inputs, steps)
}

// results describes what a step leaves behind.
func (d *Definition) results(id string) *expressions.Object {
	step := d.Steps[d.position[id]]
	path := expressions.Steps + "." + id
	left := map[string]expressions.Member{}
	switch step.Kind {
	case AgentStep:
		left[output] = expressions.Member{Kind: expressions.FreeText}
		if schema := step.Extracts.Name(); schema != "" {
			left[output] = expressions.Member{Object: d.Schemas[schema].seen(path + "." + output)}
		}
	case TaskStep:
		left[outcome] = expressions.Member{Kind: expressions.Text}
		if form := step.Form.Name(); form != "" {
			left[output] = expressions.Member{Object: d.Forms[form].seen(path + "." + output)}
		}
	}
	return &expressions.Object{Path: path, Members: left}
}
