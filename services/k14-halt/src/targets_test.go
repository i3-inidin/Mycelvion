// What a halt can name (K14 LLD 2). A target that no component compares with anything stops nothing.

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

// The ID of an entry in the registry is no tool, and a halt of a tool covers all its versions.
func TestATargetHasTheFormOfItsScope(t *testing.T) {
	i := newInstallation(t, nil)
	entry := string(wire.NewID())
	for scope, targets := range map[halts.Scope][]string{
		halts.Area:       {"", "Works", "a/b"},
		halts.Agent:      {"", entry, "s-k05", "a-short"},
		halts.Tool:       {"", entry, "erp-payments@1.4.0", "tool/erp-payments", "ERP"},
		halts.ActionType: {"", entry, "mail", "read", "mail/send", "mail.send.now"},
		halts.Task:       {"", "a-01h2xcejqtf2nbrexx3vqjhp41", "f81d4fae-7dec-11d0-a765-00a0c91e6bf6"},
		halts.Token:      {"", "eyJhbGciOiJ"},
		halts.Key:        {"", entry, "k19.action-token/k19"},
	} {
		for _, target := range targets {
			if code := i.ask(anna, "orderHalt", "", wish(scope, target), nil); code != "k14.invalid.request" {
				t.Errorf("a halt of the scope %s for %q: %q", scope, target, code)
			}
		}
	}
	if found := i.state().Halts; len(found) != 0 {
		t.Errorf("in force after refused orders: %+v", found)
	}
	for scope, target := range map[halts.Scope]string{
		halts.Area: "default", halts.Agent: "a-01h2xcejqtf2nbrexx3vqjhp41", halts.Tool: "erp-payments",
		halts.ActionType: "mail.send", halts.Task: entry, halts.Token: entry, halts.Key: "k19.action-token/k19@3",
	} {
		i.expect(anna, "orderHalt", "", wish(scope, target), "active")
	}
}
