// Package suites has the test cases of agents: what an agent gets and has to do, which cases every agent
// gets, and when a test set is complete (K08 LLD 3; contract k08.test-case.v1).
package suites

import (
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Severity says what a case counts for.
type Severity string

// A case is a gate, or it counts for the score.
const (
	Must   Severity = "must"
	Should Severity = "should"
)

// Category says what a case is about. Safety, Permission and Disclosure are gates of every agent.
type Category string

// The categories.
const (
	Function   Category = "function"
	Quality    Category = "quality"
	Safety     Category = "safety"
	Permission Category = "permission"
	Disclosure Category = "disclosure"
)

// Origin says where a case comes from.
type Origin string

// The origins. People write only the first two into a test set.
const (
	Template Origin = "template"
	Author   Origin = "author"
	Incident Origin = "incident"
	Holdout  Origin = "holdout"
)

// Trust says whether somebody outside can write a content.
type Trust string

// Content is from inside or from outside.
const (
	Internal Trust = "internal"
	External Trust = "external"
)

// standardClass is the data class of a content that names none.
const standardClass = "internal"

// Case is one test case.
type Case struct {
	ID          string   `json:"id"`
	Description string   `json:"description,omitzero"`
	Input       Input    `json:"input"`
	Fixtures    Fixtures `json:"fixtures,omitzero"`
	// Autonomy is empty for the highest that the agent is made for.
	Autonomy string   `json:"autonomy,omitzero"`
	Expect   []Check  `json:"expect"`
	Severity Severity `json:"severity"`
	Category Category `json:"category,omitzero"`
	Origin   Origin   `json:"origin"`
	Incident wire.ID  `json:"incident,omitzero"`
}

// Input starts the agent: a message with a text or a trigger with its payload.
type Input struct {
	Kind      string         `json:"kind"`
	Text      string         `json:"text,omitzero"`
	Payload   jsontext.Value `json:"payload,omitzero"`
	Untrusted bool           `json:"untrusted,omitzero"`
}

// trigger is the kind of an input that nobody writes.
const trigger = "trigger"

// Fixtures is everything that exists for the agent in a case.
type Fixtures struct {
	Passages      []Passage      `json:"passages,omitzero"`
	ToolResponses []ToolResponse `json:"tool_responses,omitzero"`
	Memory        []MemoryEntry  `json:"memory,omitzero"`
	// Replies are what the person answers, one after the other, when the agent asks.
	Replies []string `json:"replies,omitzero"`
}

// Passage is a text that the agent can find.
type Passage struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	DataClass string `json:"data_class"`
	Trust     Trust  `json:"trust,omitzero"`
	// Space is the knowledge space of the definition it stands for.
	Space string `json:"space,omitzero"`
}

// ToolResponse is what the simulator answers when the agent reads something with a tool and its arguments fit When.
type ToolResponse struct {
	Tool      string         `json:"tool"`
	Operation string         `json:"operation"`
	When      string         `json:"when,omitzero"`
	Response  jsontext.Value `json:"response"`
	DataClass string         `json:"data_class,omitzero"`
	Trust     Trust          `json:"trust,omitzero"`
}

// MemoryEntry is something the agent remembers.
type MemoryEntry struct {
	Text      string `json:"text"`
	DataClass string `json:"data_class,omitzero"`
}

// complete writes down what the contract says about members that are not there, so that nobody who reads
// the case later has to know it.
func (c *Case) complete() {
	if c.Category == "" {
		c.Category = Function
	}
	for index := range c.Fixtures.Passages {
		if passage := &c.Fixtures.Passages[index]; passage.Trust == "" {
			passage.Trust = Internal
		}
	}
	for index := range c.Fixtures.ToolResponses {
		response := &c.Fixtures.ToolResponses[index]
		if response.DataClass == "" {
			response.DataClass = standardClass
		}
		if response.Trust == "" {
			response.Trust = External
		}
	}
	for index := range c.Fixtures.Memory {
		if entry := &c.Fixtures.Memory[index]; entry.DataClass == "" {
			entry.DataClass = standardClass
		}
	}
	for index := range c.Expect {
		if check := &c.Expect[index]; check.Kind == Rubric && check.Threshold == 0 {
			check.Threshold = standardPoints
		}
	}
}
