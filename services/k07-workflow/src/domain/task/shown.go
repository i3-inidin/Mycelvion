// What a person sees for a task.

package task

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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

// Preview is the action that a later step declares (ActionPreview in the contract), as K11 has answered about it
// in a dry run (K11 LLD 3.6). The later step declares exactly this.
type Preview struct {
	ActionType string `json:"action_type"`
	// Tool is the name with the version that K04 had admitted when K11 was asked.
	Tool   string `json:"tool"`
	Target string `json:"target"`
	// Parameters are in the normal form that K11 has returned, not as K07 has worked them out.
	Parameters jsontext.Value `json:"parameters"`
	// Hash is that of the parameters, from the same answer. K07 never works it out itself.
	Hash wire.Hash `json:"params_hash"`
}

// isWhole reports whether everything is there that K11 has to say, for one version of the tool.
func (p *Preview) isWhole() bool {
	if p == nil {
		return false
	}
	_, version, _ := strings.Cut(p.Tool, "@")
	return version != "" && len(p.Parameters) > 0 && p.Hash != ""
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
