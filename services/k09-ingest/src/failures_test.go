// Tests of the reactions when something the unit needs is missing (K09 LLD 8): it refuses the delivery,
// nothing of it stays, and the same delivery works afterwards.

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
)

func TestNothingIsTakenWhileSomethingFails(t *testing.T) {
	stage := start(t, wish{})
	const text = "Trips are free."
	during := func(name, code string) func() {
		return func() {
			t.Helper()
			_, refused := stage.deliver(text, nil)
			if refused == nil || refused.Code != code {
				t.Errorf("without %s the answer is %+v instead of %s", name, refused, code)
			}
		}
	}
	stage.Chain.Fail("halted.provider")
	during("K13", "k09.halted.evidence")()
	stage.Chain.Fail("")
	stage.Vault.Fail("halted.provider")
	during("K18", "k09.halted.keys")()
	stage.Vault.Fail("")
	stage.Issuer.Fail("temporarily_unavailable")
	during("K02", "k09.halted.provider")()
	stage.Issuer.Fail("")
	knowledgetest.Outage(t, knowledgetest.Originals, during("the store", "k09.unavailable.provider"))
	storetest.Outage(t, during("the database", "k09.unavailable.provider"))
	knowledgetest.Await(t, "the database", func() bool {
		_, err := stage.records.Backlog(t.Context(), 1)
		return err == nil
	})
	if object, _, _ := stage.stored(); object != nil {
		t.Errorf("something is there: %+v", object)
	}
	if entries := stage.Chain.Entries(""); len(entries) != 0 {
		t.Errorf("entries %+v", entries)
	}
	knowledgetest.Await(t, "the unit", func() bool {
		taken, refused := stage.deliver(text, nil)
		return refused == nil && taken.New && taken.Revision == 1
	})
}
