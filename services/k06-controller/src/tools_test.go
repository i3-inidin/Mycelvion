// Tests of the tools that an agent gets in a test (K06 LLD 3.1).

package main

import (
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// tool returns a tool as K08 sends it.
func tool(name string, actions ...string) members {
	return members{
		"tool": name, "description": "Customers and their orders", "action_types": append([]string{}, actions...),
		"reads": []members{{
			"name": "search", "description": "Finds the orders of a customer", "parameters": members{
				"type": "object", "additionalProperties": false,
				"properties": members{"id": members{"type": "integer"}},
			},
		}},
	}
}

// TestAnAgentIsTestedWithAllOfItsTools is about tools that are not those of the definition: the agent would be another
// one than in operation.
func TestAnAgentIsTestedWithAllOfItsTools(t *testing.T) {
	stage := begin(t, nil)
	manifest := maps.Clone(order(nil)["manifest"].(members))
	manifest["tools"], manifest["action_types"] = []string{"crm", "mail"}, []string{"mail.send"}
	crm, mail := tool("crm@1.0.0"), tool("mail@2.1.0", "mail.send")
	for name, each := range map[string]struct {
		tools []members
		code  string
	}{
		"all of them":               {[]members{crm, mail}, ""},
		"none":                      {[]members{}, "k06.invalid.request"},
		"one is missing":            {[]members{mail}, "k06.invalid.request"},
		"one is there twice":        {[]members{crm, mail, tool("crm@1.1.0")}, "k06.invalid.request"},
		"one that it does not have": {[]members{crm, mail, tool("erp@1.0.0")}, "k06.invalid.request"},
		"nobody may do the action":  {[]members{crm, tool("mail@2.1.0", "mail.delete")}, "k06.invalid.request"},
	} {
		wanted := order(members{"manifest": manifest, "tools": each.tools})
		if _, code := stage.starts(wire.NewID(), wanted); code != each.code {
			t.Errorf("%s: %q", name, code)
		}
	}
	without := order(nil)
	delete(without, "tools")
	if _, code := stage.starts(wire.NewID(), without); code != "k06.invalid.request" {
		t.Errorf("without a word about tools: %q", code)
	}
}
