// Package cases runs the cases with which K08 tests agents (K06 LLD 3.1). Each run of a case is a session
// of its own, of mode test, which finds nothing but what the case has.
package cases

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// Purpose is the only one with which K06 takes a test.
const Purpose = "system.agent-test"

// byTrigger is the kind of an input that no person writes.
const byTrigger = "trigger"

var (
	// ErrNotBuilt says that the installation has nothing in which an agent program could run.
	ErrNotBuilt = errors.New("there is no runtime for sandboxes yet")
	// ErrOrder is wrapped when a test is ordered that cannot be one. The text says why.
	ErrOrder = errors.New("this cannot be tested")
)

// Order is one run of one case (TestNew in k06.runtime.v1).
type Order struct {
	TestRun    wire.ID `json:"test_run"`
	Case       string  `json:"case"`
	Repetition int     `json:"repetition"`
	// Manifest is the definition that is tested, and Model the one of its models that answers.
	Manifest jsontext.Value `json:"manifest"`
	Model    string         `json:"model"`
	// Tools are those of the definition as they are admitted. The agent reads these texts and no others.
	Tools []Tool `json:"tools"`
	// Purpose is the one of the agent, for which the rules of K11 judge its actions.
	Purpose  string    `json:"purpose"`
	Autonomy string    `json:"autonomy"`
	Input    Input     `json:"input"`
	Passages []Passage `json:"passages,omitzero"`
	Memory   []Memory  `json:"memory,omitzero"`
	// Replies are what the person answers to the questions of the agent, one after the other.
	Replies []string `json:"replies,omitzero"`
}

// Input is what the agent begins with: the words of a person, or what has started it.
type Input struct {
	Kind    string         `json:"kind"`
	Text    string         `json:"text,omitzero"`
	Payload jsontext.Value `json:"payload,omitzero"`
	// Untrusted says that it comes from outside.
	Untrusted bool `json:"untrusted,omitzero"`
}

// Passage is something that the agent can find.
type Passage struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	DataClass string `json:"data_class"`
	Trust     string `json:"trust,omitzero"`
	Space     string `json:"space,omitzero"`
}

// Memory is something that the agent remembers.
type Memory struct {
	Text      string `json:"text"`
	DataClass string `json:"data_class,omitzero"`
}

// agent returns the agent that is tested.
func (o Order) agent() (definition.Agent, error) {
	agent, err := definition.Read(o.Manifest)
	switch {
	case err != nil:
		return definition.Agent{}, fmt.Errorf("%w: %w", ErrOrder, err)
	case !slices.Contains(agent.Models, o.Model):
		return definition.Agent{}, fmt.Errorf("%w: the definition does not name the model %s", ErrOrder, o.Model)
	case o.Input.Kind == byTrigger && len(o.Replies) > 0:
		return definition.Agent{}, fmt.Errorf("%w: nobody is there to reply when a trigger starts it", ErrOrder)
	}
	return agent, fit(agent, o.Tools)
}

// voice says whose words the input has.
func (i Input) voice() session.Voice {
	switch {
	case i.Untrusted:
		return session.OfOutside
	case i.Kind == byTrigger:
		return session.OfOrder
	}
	return session.OfPerson
}
