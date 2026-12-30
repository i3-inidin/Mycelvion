// Tests of the registry when what it needs does not answer: it registers nothing and says why.

package main

import (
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
	storetest.Outage(t, func() {
		if code := stage.do(read, nil); code != "halted.provider" {
			t.Errorf("reading: %q", code)
		}
	})
	stage.wait("the entry after the outage", func() bool { return stage.do(read, nil) == "" })
}
