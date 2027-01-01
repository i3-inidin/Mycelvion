// What a person sees for a task (K07 LLD 2 and 3.1).

package definition

import (
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// Source is where something comes from that a task shows.
type Source struct {
	// Name is inputs or the ID of an earlier step.
	Name string
	// Fields describe the values. A text that an agent has written has none.
	Fields map[string]Field
	// Always says that every run has it there; otherwise a run may have gone past the step.
	Always bool
}

// Shows returns what a task shows, in the order of the definition.
func (d *Definition) Shows(task *Step) []Source {
	before := d.past()[d.position[task.ID]]
	sources := make([]Source, len(task.Shows))
	for index, name := range task.Shows {
		if name == expressions.Inputs {
			sources[index] = Source{Name: name, Fields: d.Inputs, Always: true}
			continue
		}
		step := d.Steps[d.position[name]]
		described := d.Schemas[step.Extracts.Name()]
		if step.Kind == TaskStep {
			described = d.Forms[step.Form.Name()]
		}
		sources[index] = Source{Name: name, Fields: described.Properties, Always: before.always[name]}
	}
	return sources
}

// Planned is the action of a later step as the definition and the run give it. K11 has to be asked about it
// before anybody sees it (K11 LLD 3.6).
type Planned struct {
	ActionType string
	// Tool is the name of the tool without a version, because a definition names none.
	Tool   string
	Target string
	// DataClass is that of the later step. K11 gets it, or it leaves out the rules for certain classes.
	DataClass string
	// Parameters are as the expression gives them, not in the normal form of K11.
	Parameters jsontext.Value
}

// Planned returns the action that a task shows, and whether it shows one.
func (d *Definition) Planned(task *Step, run expressions.Values) (planned Planned, shown bool, err error) {
	action, there := d.Step(task.Preview)
	if !there {
		return Planned{}, false, nil
	}
	parameters, err := action.Params.JSON(run)
	if err != nil {
		return Planned{}, true, unusable(action.place + "/params")
	}
	return Planned{
		ActionType: action.ActionType, Tool: action.Tool, Target: action.Target, DataClass: action.DataClass,
		Parameters: parameters,
	}, true, nil
}
