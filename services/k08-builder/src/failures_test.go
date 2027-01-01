// Tests of drafts when what K08 needs does not answer: nothing changes, and the answer says why.

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
)

func TestWithoutTheRegistryOrADecisionNothingChanges(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft := stage.begun(nil)
	read := request{by: owner, operation: "getDraft", draft: draft.ID}
	begin := request{by: owner, operation: "createDraft", key: "later", body: members{"entry": draft.Entry}}
	list := request{by: owner, operation: "listDrafts"}
	stage.directory.fail("halted.provider", "")
	for _, asked := range []request{read, begin, list} {
		if code := stage.do(asked, nil); code != "halted.provider" {
			t.Errorf("%s without K04: %q", asked.operation, code)
		}
	}
	stage.directory.fail("", "")
	stage.Rules.Fail("halted.provider")
	if code := stage.do(begin, nil); code != "halted.provider" {
		t.Errorf("without K03: %q", code)
	}
	if code := stage.do(read, nil); code != "" {
		t.Errorf("reading needs only K04: %q", code)
	}
	stage.Rules.Fail("")
	stage.must(begin, nil)
	var found []drafts.Summary
	stage.must(list, &found)
	if len(found) != 2 {
		t.Errorf("drafts %+v", found)
	}
}

// It stops the database server of all tests, so no other one runs at the same time.
func TestWithoutItsDatabaseTheBuilderHalts(t *testing.T) {
	stage := start(t)
	draft := stage.begun(nil)
	begin := request{by: owner, operation: "createDraft", key: "during", body: members{"agent": newAgent(nil)}}
	storetest.Outage(t, func() {
		for _, asked := range []request{begin, {by: owner, operation: "getDraft", draft: draft.ID}} {
			if code := stage.do(asked, nil); code != "halted.provider" {
				t.Errorf("%s: %q", asked.operation, code)
			}
		}
	})
	stage.wait("the draft after the outage", func() bool { return stage.do(begin, nil) == "" })
	if entries := stage.directory.agents(); len(entries) != 2 {
		t.Errorf("entries %+v", entries)
	}
}
