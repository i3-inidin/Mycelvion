// Tests of the registry when what it needs does not answer: it registers nothing and says why.

package main

import (
	"net/url"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

func TestWithoutProofOrDecisionNothingIsRegistered(t *testing.T) {
	stage := start(t, nil)
	wanted := request{by: owner, operation: "registerEntry", body: entry(registry.Agent, nil)}
	stage.Chain.Fail("halted.provider")
	if code := stage.do(wanted, nil); code != "halted.evidence" {
		t.Errorf("without the evidence chain: %q", code)
	}
	stage.Chain.Fail("")
	stage.Rules.Fail("halted.provider")
	if code := stage.do(wanted, nil); code != "halted.provider" {
		t.Errorf("without a decision: %q", code)
	}
	if code := stage.do(request{by: owner, operation: "listEntries"}, nil); code != "" {
		t.Errorf("an empty list needs no decision: %q", code)
	}
	stage.Rules.Fail("")
	if found := stage.list(request{by: owner}); len(found) != 0 {
		t.Errorf("entries %v", found)
	}
}

func TestWithoutItsDatabaseTheRegistryHalts(t *testing.T) {
	stage := start(t, nil)
	made := stage.register(entry(registry.Agent, nil))
	read := request{component: "k06", operation: "getEntry", entry: made.ID}
	check := request{component: "k03", operation: "checkAdmission", query: url.Values{
		"kind": {"agent"}, "subject": {string(made.ID)}, "area": {"works"},
	}}
	storetest.Outage(t, func() {
		for what, asked := range map[string]request{"reading": read, "a check": check} {
			if code := stage.do(asked, nil); code != "halted.provider" {
				t.Errorf("%s: %q", what, code)
			}
		}
	})
	stage.wait("the entry after the outage", func() bool { return stage.do(read, nil) == "" })
}
