// The binding of a decision: the hash of what somebody decides about (K07 LLD 3.1). Its form is a proposal
// that has to be confirmed (K07 LLD 8, L07-4).

package task

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// form names the form of the content, so that a later form never has the hash of this one.
const form = "k07.binding/1"

// bound is the content (Bound in the contract). It has exactly the parts that the decision names.
type bound struct {
	Form string  `json:"form"`
	Run  wire.ID `json:"run"`
	Step string  `json:"step"`

	Definition wire.Hash      `json:"definition,omitzero"`
	Inputs     jsontext.Value `json:"inputs,omitzero"`
	Outputs    *outputs       `json:"outputs,omitzero"`
	Preview    *action        `json:"preview,omitzero"`
}

// outputs are those of earlier steps.
type outputs struct {
	Shown  []output `json:"shown"`
	Absent []string `json:"absent,omitzero"`
}

// output is what one step has left behind.
type output struct {
	From  string         `json:"from"`
	Value jsontext.Value `json:"value"`
}

// action is the one that comes later.
type action struct {
	ActionType string    `json:"action_type"`
	Tool       string    `json:"tool"`
	Target     string    `json:"target"`
	Parameters wire.Hash `json:"params_hash"`
}

// Bind returns the hash of what a person sees and decides about, or nothing for a task that binds nothing. A
// part that the decision names and that is not there is an error.
func (t *Task) Bind(seen Content) (wire.Hash, error) {
	if t.Step.Decision == nil || len(t.Step.Decision.BindsTo) == 0 {
		return "", nil
	}
	if t.Run == "" {
		return "", fmt.Errorf("the decision %s belongs to no run", t.Step.ID)
	}
	content := bound{Form: form, Run: t.Run, Step: t.Step.ID}
	for _, part := range t.Step.Decision.BindsTo {
		if !content.take(part, t, seen) {
			return "", fmt.Errorf("the decision %s binds the %s, which is not there", t.Step.ID, part)
		}
	}
	text, err := wire.Canonical(content)
	if err != nil {
		return "", fmt.Errorf("the content of the decision %s: %w", t.Step.ID, err)
	}
	return wire.SHA256(text), nil
}

// take adds a part to the content and reports whether all of it is there.
func (b *bound) take(part string, about *Task, seen Content) bool {
	switch part {
	case "definition":
		b.Definition = about.Definition.Hash
		return b.Definition != ""
	case "inputs":
		for _, each := range seen.Shows {
			if each.From == expressions.Inputs {
				b.Inputs = each.Value
			}
		}
		return len(b.Inputs) > 0
	case "outputs":
		return b.takeOutputs(seen)
	case "preview":
		if !seen.Preview.isWhole() {
			return false
		}
		b.Preview = &action{
			ActionType: seen.Preview.ActionType, Tool: seen.Preview.Tool, Target: seen.Preview.Target,
			Parameters: seen.Preview.Hash,
		}
		return true
	}
	return false
}

// takeOutputs adds what earlier steps have left behind, and which of them the run has gone past.
func (b *bound) takeOutputs(seen Content) bool {
	left := &outputs{Shown: []output{}, Absent: seen.Absent}
	for _, each := range seen.Shows {
		if each.From == expressions.Inputs {
			continue
		}
		if len(each.Value) == 0 {
			return false
		}
		left.Shown = append(left.Shown, output{From: each.From, Value: each.Value})
	}
	b.Outputs = left
	return len(left.Shown)+len(left.Absent) > 0
}
