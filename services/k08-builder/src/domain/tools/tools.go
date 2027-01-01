// Package tools has what an agent gets to know about its tools: the texts that K04 has admitted, and never what the
// server of a tool says about itself (K08 LLD 4.5; contracts k04.manifest.v1 and k06.runtime.v1).
package tools

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Operation is something that an agent can read with a tool (ReadingOperation in the contract).
type Operation struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  jsontext.Value `json:"parameters"`
}

// Given is what K06 gives an agent of a tool (TestTool in the contract).
type Given struct {
	// Tool is the name with the version, e.g. crm@1.4.0.
	Tool        string      `json:"tool"`
	Description string      `json:"description"`
	Reads       []Operation `json:"reads"`
	// ActionTypes are those that the admission allows.
	ActionTypes []string `json:"action_types"`
}

// Tool is the version of a tool that is admitted in the area of an agent.
type Tool struct {
	Given
	Hash wire.Hash `json:"manifest_hash"`
}

// Tested says which version of a tool an agent was tested with (TestedTool in the contract).
type Tested struct {
	Tool string    `json:"tool"`
	Hash wire.Hash `json:"manifest_hash"`
}

// Name returns the name without the version.
func (g Given) Name() string {
	name, _, _ := strings.Cut(g.Tool, "@")
	return name
}

// Has reports whether an agent can read something with the tool under this name.
func (g Given) Has(operation string) bool {
	return slices.ContainsFunc(g.Reads, func(each Operation) bool { return each.Name == operation })
}

// Find returns the tool with a name, or nil when it is not admitted.
func Find(admitted []Tool, name string) *Tool {
	index := slices.IndexFunc(admitted, func(each Tool) bool { return each.Name() == name })
	if index < 0 {
		return nil
	}
	return &admitted[index]
}

// Missing says what an agent with these tools and action types needs and does not get, or nothing. Without all of
// it the agent would be another one in its tests than in operation.
func Missing(admitted []Tool, names, actionTypes []string) string {
	for _, name := range names {
		if Find(admitted, name) == nil {
			return "tools: " + name + " is not admitted in the area of the agent"
		}
	}
	for _, action := range actionTypes {
		if !slices.ContainsFunc(admitted, func(each Tool) bool { return slices.Contains(each.ActionTypes, action) }) {
			return "action_types: none of the tools of the agent may do " + action + " in its area"
		}
	}
	return ""
}

// ForAgent returns what K06 gives the agent.
func ForAgent(admitted []Tool) []Given {
	made := make([]Given, len(admitted))
	for index, each := range admitted {
		made[index] = each.Given
	}
	return made
}

// Versions returns the versions of tools, for a report.
func Versions(admitted []Tool) []Tested {
	made := make([]Tested, len(admitted))
	for index, each := range admitted {
		made[index] = Tested{Tool: each.Tool, Hash: each.Hash}
	}
	return made
}

// OnlyInTests returns the tools with which an agent reads in tests and cannot read in operation, because there is no
// way for it yet (K04 LLD 2.1). Whoever builds that way takes this function away.
func OnlyInTests(admitted []Tool) []string {
	made := []string{}
	for _, each := range admitted {
		if len(each.Reads) > 0 {
			made = append(made, each.Tool)
		}
	}
	return made
}
