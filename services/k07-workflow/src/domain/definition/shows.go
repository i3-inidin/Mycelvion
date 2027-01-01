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

// Preview is the action that a later step will declare (ActionPreview in the contract).
type Preview struct {
	ActionType string         `json:"action_type"`
	Tool       string         `json:"tool"`
	Target     string         `json:"target"`
	Parameters jsontext.Value `json:"parameters"`
}

// Preview returns the action whose parameters a task shows, and whether it shows one. The action has to get
// exactly these parameters later; they are not worked out again.
func (d *Definition) Preview(task *Step, run expressions.Values) (preview Preview, shown bool, err error) {
	action, there := d.Step(task.Preview)
	if !there {
		return Preview{}, false, nil
	}
	parameters, err := action.Params.JSON(run)
	if err != nil {
		return Preview{}, true, unusable(action.place + "/params")
	}
	return Preview{
		ActionType: action.ActionType, Tool: action.Tool, Target: action.Target, Parameters: parameters,
	}, true, nil
}
