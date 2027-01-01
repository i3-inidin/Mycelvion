// The names of tools: K11 calls a tool by its name, and a halt names it (K04 LLD 2.3).

package main

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

func TestAToolHasANameThatAHaltCanUse(t *testing.T) {
	stage := start(t, map[string]string{"KINDS": "tool"})
	tool := func(subject string) map[string]any {
		return entry(registry.Tool, map[string]any{"subject": subject})
	}
	for name, subject := range map[string]string{
		"the ID of an entry":    string(wire.NewID()),
		"an ID of another kind": "3f2b8c1e-5d47-4a90-9c36-7be1d0a4f852",
		"capital letters":       "Mail",
		"an action type":        "mail.send",
		"a path":                "mail/send",
		"one letter":            "m",
		"more than 63 letters":  strings.Repeat("m", 64),
	} {
		code := stage.do(request{by: admin, operation: "registerEntry", body: tool(subject)}, nil)
		if code != "invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	for _, subject := range []string{"mail-gateway", "3f2b8c1e-erp", strings.Repeat("m", 63)} {
		stage.register(tool(subject))
	}
}
