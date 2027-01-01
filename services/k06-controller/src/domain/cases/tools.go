// What an agent gets to know about its tools in a test (K06 LLD 3.1, K08 LLD 4.5).

package cases

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/definition"
)

// Tool is a tool of the definition as K04 has admitted it (TestTool in k06.runtime.v1).
type Tool struct {
	// Name has the version, e.g. crm@1.4.0.
	Name        string      `json:"tool"`
	Description string      `json:"description"`
	Reads       []Operation `json:"reads"`
	ActionTypes []string    `json:"action_types"`
}

// Operation is something that the agent can read with a tool.
type Operation struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  jsontext.Value `json:"parameters"`
}

// fit returns an error unless these are exactly the tools of the definition, and one of them may do each of its
// action types. With others the agent would be another one than in operation, and nobody would see it in the verdict.
func fit(agent definition.Agent, tools []Tool) error {
	var given []string
	for _, tool := range tools {
		name, _, _ := strings.Cut(tool.Name, "@")
		switch {
		case !slices.Contains(agent.Tools, name):
			return fmt.Errorf("%w: the definition does not name the tool %s", ErrOrder, name)
		case slices.Contains(given, name):
			return fmt.Errorf("%w: the tool %s is there twice", ErrOrder, name)
		}
		given = append(given, name)
	}
	for _, name := range agent.Tools {
		if !slices.Contains(given, name) {
			return fmt.Errorf("%w: the tool %s of the definition is missing", ErrOrder, name)
		}
	}
	for _, action := range agent.ActionTypes {
		if !slices.ContainsFunc(tools, func(tool Tool) bool { return slices.Contains(tool.ActionTypes, action) }) {
			return fmt.Errorf("%w: none of the tools may do %s", ErrOrder, action)
		}
	}
	return nil
}
