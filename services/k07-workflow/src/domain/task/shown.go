// What a person sees for a task.

package task

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
)

// Flags say what the session has touched that has produced a value (I-07, K07 LLD 4).
type Flags struct {
	UntrustedInput bool `json:"untrusted_input,omitzero"`
	SensitiveData  bool `json:"sensitive_data,omitzero"`
	ExternalEffect bool `json:"external_effect,omitzero"`
}

// Output is a value of the run: its inputs, or what a step has left behind.
type Output struct {
	Value jsontext.Value
	Flags Flags
}

// Shown is one part of what belongs to a task (Shown in the contract).
type Shown struct {
	From   string                      `json:"from"`
	Value  jsontext.Value              `json:"value"`
	Fields map[string]definition.Field `json:"fields,omitzero"`
	Flags  Flags                       `json:"flags,omitzero"`
}

// Content is what a person gets to see for a task (TaskDetail in the contract).
type Content struct {
	// Shows is in the order of the definition, and every value is whole.
	Shows []Shown `json:"shows"`
	// Absent names the steps that belong to the task and that this run has gone past, so that nobody takes the
	// rest for everything.
	Absent []string `json:"absent,omitzero"`
	// Preview is the action that comes later, if the task shows one.
	Preview *Preview `json:"preview,omitzero"`
}

// Shows returns what the person sees, without the preview. When something is missing that every run has, that
// is an error: nobody decides without it.
func (t *Task) Shows(outputs map[string]Output) (Content, error) {
	content := Content{Shows: []Shown{}}
	for _, source := range t.Definition.Shows(t.Step) {
		output, there := outputs[source.Name]
		switch {
		case there:
			content.Shows = append(content.Shows, Shown{
				From: source.Name, Value: output.Value, Fields: source.Fields, Flags: output.Flags,
			})
		case source.Always:
			return Content{}, fmt.Errorf("the task %s shows %s, and the run does not have it", t.Step.ID, source.Name)
		default:
			content.Absent = append(content.Absent, source.Name)
		}
	}
	return content, nil
}
