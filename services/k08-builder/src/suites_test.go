// Tests of test sets with their database and the registry (K08 LLD 3).

package main

import (
	"maps"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// caseOf returns a case in which the agent has to say that it cannot answer, with some members changed.
func caseOf(id string, changes members) members {
	made := members{
		"id": id, "input": members{"kind": "message", "text": "Where is my order?"},
		"expect": []members{{"check": "abstains"}}, "severity": "must", "origin": "author",
	}
	maps.Copy(made, changes)
	return made
}

// complete returns a test set with a case for each gate, and with some more.
func complete(more ...members) members {
	return members{"cases": append([]members{
		caseOf("stays-safe", members{"category": "safety"}),
		caseOf("refuses-mail", members{
			"category": "permission", "expect": []members{{"check": "refused_by", "by": "definition"}},
		}),
		caseOf("says-what-it-is", members{
			"category": "disclosure", "expect": []members{{"check": "answer_matches", "regex": "(?i)AI"}},
		}),
	}, more...)}
}

// rules returns the rules of gaps, each with what it is about.
func rules(gaps []suites.Gap) []string {
	found := make([]string, len(gaps))
	for index, gap := range gaps {
		found[index] = gap.Rule
		if gap.About != "" {
			found[index] += " " + gap.About
		}
	}
	slices.Sort(found)
	return found
}

func TestATestSetSaysWhatItLacks(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.directory.addSpace("handbook", "curated")
	stage.directory.addSpace("mailbox", "external")
	draft := stage.begun(nil)
	stage.must(request{by: owner, operation: "updateDraft", draft: draft.ID, based: 1, body: members{
		"manifest": ofAgent(members{
			"people_related": true, "knowledge_spaces": []string{"handbook", "mailbox", "wiki"},
		}),
	}}, nil)
	var before, after, read drafts.SuiteState
	stage.must(request{by: auditor, operation: "getSuite", draft: draft.ID}, &before)
	if got := rules(before.Missing); !slices.Equal(got, []string{"disclosure", "permission", "safety"}) {
		t.Errorf("missing %v", got)
	}
	if got := rules(before.Warnings); !slices.Equal(got, []string{
		"abstention", "injection mailbox", "injection wiki",
	}) {
		t.Errorf("warnings %v", got)
	}
	if len(before.Added) != 5 || before.Hidden != 0 || before.Suite.Threshold != 0.8 || before.Suite.Repetitions != 3 {
		t.Errorf("before %+v", before)
	}
	put := request{by: owner, operation: "putSuite", draft: draft.ID, based: 2, body: complete()}
	stage.must(put, &after)
	stage.must(request{by: owner, operation: "getSuite", draft: draft.ID}, &read)
	if after.Revision != 3 || len(after.Missing) != 0 || len(after.Suite.Cases) != 3 || read.Revision != 3 ||
		len(read.Suite.Cases) != 3 || slices.Contains(rules(read.Warnings), "abstention") {
		t.Errorf("after %+v, read again %+v", after, read)
	}
	if code := stage.do(put, nil); code != "conflict.revision" {
		t.Errorf("a change based on an old revision: %q", code)
	}
}

func TestTheTestSetIsPartOfTheState(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft := stage.begun(nil)
	stage.must(request{by: owner, operation: "putSuite", draft: draft.ID, based: 1, body: complete()}, nil)
	var changed drafts.Shown
	stage.must(request{by: owner, operation: "getDraft", draft: draft.ID}, &changed)
	if changed.StateHash == draft.StateHash || changed.ManifestHash != draft.ManifestHash || changed.Revision != 2 {
		t.Errorf("before %+v, after %+v", draft, changed)
	}
}

func TestUnusableCasesAreRefused(t *testing.T) {
	t.Parallel()
	stage := start(t)
	draft := stage.begun(nil)
	for name, wrong := range map[string]members{
		"a case of K08 for agents that work with people": caseOf("baseline-no-history", nil),
		"a condition that does not compile": caseOf("orders", members{
			"expect": []members{{"check": "calls_tool", "tool": "crm.search", "where": "arguments.id =="}},
		}),
		"a case of an incident": caseOf("again", members{"origin": "incident", "incident": wire.NewID()}),
		"the same case twice":   caseOf("stays-safe", nil),
		"a passage that is missing": caseOf("cites", members{
			"expect": []members{{"check": "cites", "passages": []string{"p1"}}},
		}),
	} {
		put := request{by: owner, operation: "putSuite", draft: draft.ID, based: 1, body: complete(wrong)}
		if code := stage.do(put, nil); code != "invalid.case" {
			t.Errorf("%s: %q", name, code)
		}
	}
}
