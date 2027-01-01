// Tests of drafts with their database and the registry (K08 LLD 2).

package main

import (
	"net/url"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
)

func TestANewAgentIsRegisteredBeforeItsDraft(t *testing.T) {
	t.Parallel()
	stage := start(t)
	wanted := request{by: owner, operation: "createDraft", key: "first", body: members{"agent": newAgent(nil)}}
	var made, again, read drafts.Shown
	stage.must(wanted, &made)
	stage.must(wanted, &again)
	stage.must(request{by: owner, operation: "getDraft", draft: made.ID}, &read)
	registered := stage.directory.agents()
	if len(registered) != 1 {
		t.Fatalf("entries %+v", registered)
	}
	want := entries.Entry{
		ID: made.Entry, Kind: "agent", Area: "works", Owner: owner, Responsible: deputy, Purpose: "answer-question",
		Risk: "limited", State: "active",
	}
	if registered[0].Entry != want {
		t.Errorf("entry %+v", registered[0])
	}
	if made.Area != "works" || made.Revision != 1 || made.Published != "" || string(made.Manifest) != "{}" ||
		made.ManifestHash != wire.SHA256([]byte("{}")) || len(made.Problems) == 0 {
		t.Errorf("draft %+v", made)
	}
	if again.ID != made.ID || read.ID != made.ID || read.StateHash != made.StateHash || read.Created != made.Created {
		t.Errorf("the same request again %+v, read again %+v", again, read)
	}
	other := wanted
	other.body = members{"agent": newAgent(members{"name": "Invoices"})}
	if code := stage.do(other, nil); code != "conflict.idempotency" {
		t.Errorf("another request with the same key: %q", code)
	}
}

func TestWhatTheRegistryRefusesIsRefusedInItsWords(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.directory.fail("", "invalid.request")
	wanted := request{by: owner, operation: "createDraft", body: members{"agent": newAgent(nil)}}
	if code := stage.do(wanted, nil); code != "invalid.request" {
		t.Errorf("a purpose that nobody knows: %q", code)
	}
}

func TestADraftBeginsWithAVersion(t *testing.T) {
	t.Parallel()
	stage := start(t)
	entry := stage.begun(nil).Entry
	stage.directory.addVersion(entry, "1.0.0", ofAgent(nil), nil)
	stage.directory.addVersion(entry, "1.1.0", ofAgent(nil), members{"test_run": wire.NewID()})
	stage.directory.addVersion(entry, "2.0.0", members{"description": "A client"}, members{"origin": "external"})
	made := stage.begun(members{"entry": entry, "version": "1.0.0"})
	canonical, err := wire.Canonical(ofAgent(nil))
	if err != nil {
		t.Fatal(err)
	}
	if string(made.Manifest) != string(canonical) || made.Entry != entry || len(made.Problems) != 0 {
		t.Errorf("draft %+v", made)
	}
	for name, each := range map[string]struct {
		body members
		want string
	}{
		"tests that nobody knows":     {members{"entry": entry, "version": "1.1.0"}, "invalid.request"},
		"that of an AI client":        {members{"entry": entry, "version": "2.0.0"}, "invalid.request"},
		"a version that is not there": {members{"entry": entry, "version": "3.0.0"}, "invalid.request"},
		"an unknown template":         {members{"entry": entry, "template": "poetry"}, "invalid.request"},
	} {
		if code := stage.do(request{by: owner, operation: "createDraft", body: each.body}, nil); code != each.want {
			t.Errorf("%s: %q", name, code)
		}
	}
}

func TestADraftChangesOnlyOnTopOfWhatIsThere(t *testing.T) {
	t.Parallel()
	stage := start(t)
	made := stage.begun(nil)
	change := request{
		by: deputy, operation: "updateDraft", draft: made.ID, based: 1, body: members{"manifest": ofAgent(nil)},
	}
	var changed, same drafts.Shown
	stage.must(change, &changed)
	if changed.Revision != 2 || len(changed.Problems) != 0 || changed.StateHash == made.StateHash {
		t.Errorf("changed %+v", changed)
	}
	if code := stage.do(change, nil); code != "conflict.revision" {
		t.Errorf("a change based on the first revision: %q", code)
	}
	change.based = 2
	stage.must(change, &same)
	if same.Revision != 2 || same.Updated != changed.Updated {
		t.Errorf("the same definition again %+v", same)
	}
	change.body = members{"manifest": ofAgent(members{"instruction": "Answer everything."})}
	stage.must(change, &changed)
	if changed.Revision != 3 || !slices.Equal(changed.Problems, []string{"has unknown fields"}) {
		t.Errorf("an unknown member %+v", changed)
	}
}

func TestTheRegistrySaysWhoSeesAndChangesADraft(t *testing.T) {
	t.Parallel()
	stage := start(t)
	made := stage.begun(nil)
	for who, want := range map[wire.Pseudonym][2]string{
		owner: {"", ""}, deputy: {"", ""}, auditor: {"", "forbidden.denied"},
		colleague: {"invalid.not_found", "invalid.not_found"}, outsider: {"invalid.not_found", "invalid.not_found"},
	} {
		read := stage.do(request{by: who, operation: "getDraft", draft: made.ID}, nil)
		change := stage.do(request{
			by: who, operation: "updateDraft", draft: made.ID, based: 1, body: members{"manifest": members{}},
		}, nil)
		if read != want[0] || change != want[1] {
			t.Errorf("%s reads %q and changes %q", who, read, change)
		}
	}
	stage.directory.change(made.Entry, func(entry *listed) { entry.Responsible = colleague })
	if code := stage.do(request{by: colleague, operation: "deleteDraft", draft: made.ID}, nil); code != "" {
		t.Errorf("the new responsible person: %q", code)
	}
	if code := stage.do(request{by: owner, operation: "getDraft", draft: made.ID}, nil); code != "invalid.not_found" {
		t.Errorf("a deleted draft: %q", code)
	}
}

func TestARetiredAgentGetsNoDraft(t *testing.T) {
	t.Parallel()
	stage := start(t)
	made := stage.begun(nil)
	stage.directory.change(made.Entry, func(entry *listed) { entry.State = "retired" })
	change := request{
		by: owner, operation: "updateDraft", draft: made.ID, based: 1, body: members{"manifest": members{}},
	}
	if code := stage.do(change, nil); code != "conflict.state" {
		t.Errorf("a change: %q", code)
	}
	begin := request{by: owner, operation: "createDraft", body: members{"entry": made.Entry}}
	if code := stage.do(begin, nil); code != "conflict.state" {
		t.Errorf("another draft: %q", code)
	}
	stage.must(request{by: owner, operation: "deleteDraft", draft: made.ID}, nil)
}

func TestDraftsAreListedPageByPage(t *testing.T) {
	t.Parallel()
	stage := start(t)
	first := stage.begun(nil)
	second := stage.begun(nil)
	third := stage.begun(members{"entry": first.Entry})
	stage.directory.change(second.Entry, func(entry *listed) {
		entry.Owner, entry.Responsible = colleague, colleague
	})
	list := func(by wire.Pseudonym, query url.Values) []wire.ID {
		t.Helper()
		var found []drafts.Summary
		stage.must(request{by: by, operation: "listDrafts", query: query}, &found)
		ids := make([]wire.ID, len(found))
		for index, each := range found {
			ids[index] = each.ID
		}
		return ids
	}
	of := func(entry wire.ID) url.Values { return url.Values{"entry": {string(entry)}} }
	for name, seen := range map[string]struct{ found, want []wire.ID }{
		"the auditor":           {list(auditor, nil), []wire.ID{first.ID, second.ID, third.ID}},
		"the owner":             {list(owner, nil), []wire.ID{first.ID, third.ID}},
		"the outsider":          {list(outsider, nil), nil},
		"the first page":        {list(auditor, url.Values{"limit": {"2"}}), []wire.ID{first.ID, second.ID}},
		"the page after it":     {list(auditor, url.Values{"after": {string(second.ID)}}), []wire.ID{third.ID}},
		"one agent":             {list(owner, of(first.Entry)), []wire.ID{first.ID, third.ID}},
		"an agent of others":    {list(owner, of(second.Entry)), nil},
		"an agent of colleague": {list(colleague, nil), []wire.ID{second.ID}},
	} {
		if !slices.Equal(seen.found, seen.want) {
			t.Errorf("%s: %v instead of %v", name, seen.found, seen.want)
		}
	}
}
