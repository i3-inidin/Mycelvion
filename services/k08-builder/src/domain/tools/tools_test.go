package tools_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// The tools of a test: one only reads, one only acts.
var admitted = []tools.Tool{
	{Given: tools.Given{Tool: "crm@1.4.0", Reads: []tools.Operation{{Name: "search"}}}, Hash: "sha256:one"},
	{Given: tools.Given{Tool: "mail@2.0.1", ActionTypes: []string{"mail.send"}}, Hash: "sha256:two"},
}

func TestAnAgentNeedsAllItsTools(t *testing.T) {
	for name, each := range map[string]struct {
		tools, actions []string
		want           string
	}{
		"nothing":                 {nil, nil, ""},
		"what is there":           {[]string{"crm", "mail"}, []string{"mail.send"}, ""},
		"a tool nobody admitted":  {[]string{"crm", "erp"}, nil, "tools: erp is not admitted in the area of the agent"},
		"a name that only begins": {[]string{"cr"}, nil, "tools: cr is not admitted in the area of the agent"},
		"an action without a tool": {[]string{"crm"}, []string{"file.write"},
			"action_types: none of the tools of the agent may do file.write in its area"},
	} {
		if found := tools.Missing(admitted, each.tools, each.actions); found != each.want {
			t.Errorf("%s: %q", name, found)
		}
	}
}

func TestWhatOthersGetToKnowAboutTools(t *testing.T) {
	if found := tools.Find(admitted, "crm"); found == nil || !found.Has("search") || found.Has("delete") {
		t.Errorf("crm is %+v", found)
	}
	if given := tools.ForAgent(admitted); len(given) != 2 || given[0].Tool != "crm@1.4.0" || given[1].Name() != "mail" {
		t.Errorf("the agent gets %+v", given)
	}
	if versions := tools.Versions(admitted); len(versions) != 2 || versions[1] != (tools.Tested{
		Tool: "mail@2.0.1", Hash: "sha256:two",
	}) {
		t.Errorf("the versions are %+v", versions)
	}
	if only := tools.OnlyInTests(admitted); !slices.Equal(only, []string{"crm@1.4.0"}) {
		t.Errorf("only in tests: %q", only)
	}
}
