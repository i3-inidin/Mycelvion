// Tests of entries with their database, the evidence chain and the events (K04 LLD 2, 2.3 and 3.4).

package main

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// register adds an entry of the owner.
func (s *stage) register(wanted map[string]any) registry.Entry {
	s.t.Helper()
	var made registry.Entry
	s.must(request{by: owner, operation: "registerEntry", body: wanted}, &made)
	return made
}

// change changes an entry and returns the code of an error.
func (s *stage) change(by wire.Pseudonym, id wire.ID, changes map[string]any) string {
	s.t.Helper()
	return s.do(request{by: by, operation: "changeEntry", entry: id, body: changes}, nil)
}

// list returns the names of the entries in a list.
func (s *stage) list(wanted request) []string {
	s.t.Helper()
	wanted.operation = "listEntries"
	var found []registry.Entry
	s.must(wanted, &found)
	names := make([]string, len(found))
	for index, one := range found {
		names[index] = one.Name
	}
	return names
}

// fields returns the fields of an entry of the evidence chain as a text, without their order.
func fields(t *testing.T, proof trusttest.Entry) string {
	t.Helper()
	var found map[string]any
	if err := json.Unmarshal(proof.Fields, &found); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(found)
}

// proofValue returns one field of a proof, or nothing.
func proofValue(t *testing.T, proof trusttest.Entry, name string) string {
	t.Helper()
	var found map[string]any
	if err := json.Unmarshal(proof.Fields, &found); err != nil {
		t.Fatal(err)
	}
	value, _ := found[name].(string)
	return value
}

func TestARegisteredEntryIsProvenThenAnnounced(t *testing.T) {
	stage, listener := startWithEvents(t)
	made := stage.register(entry(registry.Agent, nil))
	if made.Subject != string(made.ID) || made.State != registry.Active || made.Created.IsZero() {
		t.Errorf("entry %+v", made)
	}
	proof := stage.Chain.Only(t, "k04.entry")
	want := fmt.Sprint(map[string]any{
		"entry": made.ID, "kind": "agent", "subject": made.ID, "area": "works", "change": "registered",
		"risk_class": "limited", "purpose": "answer-question",
	})
	if found := fields(t, proof); found != want || proof.Principal != owner {
		t.Errorf("proof of %s: %s, not %s", proof.Principal, found, want)
	}
	if text := fmt.Sprint(proof.Persons); len(proof.Persons) != 2 ||
		!strings.Contains(text, `{"owner":"`+string(owner)+`"}`) ||
		!strings.Contains(text, `{"responsible":"`+string(deputy)+`"}`) {
		t.Errorf("people of the proof %s", text)
	}
	stage.wait("the event", func() bool { return len(listener.data(t, "k04.entry.changed")) == 1 })
	data := listener.data(t, "k04.entry.changed")[0]
	if data["evidence"] == nil {
		t.Error("the event does not name its proof")
	}
	delete(data, "evidence")
	told := map[string]any{
		"entry": string(made.ID), "kind": "agent", "subject": string(made.ID), "area": "works", "change": "registered",
	}
	if !maps.Equal(data, told) {
		t.Errorf("event %v", data)
	}
}

func TestAnEntryNeedsWhatItsKindNeeds(t *testing.T) {
	stage := start(t, map[string]string{"KINDS": "agent,model,skill"})
	agent := func(member, value string) map[string]any {
		return entry(registry.Agent, map[string]any{member: value})
	}
	for name, wanted := range map[string]map[string]any{
		"an agent with a subject":       agent("subject", "x"),
		"a model without one":           entry(registry.Model, nil),
		"a skill with a malformed name": entry(registry.Skill, map[string]any{"subject": "Write:it"}),
		"an agent for every area":       agent("area", "installation"),
		"a service as the owner":        agent("owner", "s-k09"),
		"an unknown purpose":            agent("purpose", "fun"),
		"a purpose that has no agents":  agent("purpose", "audit"),
		"a purpose of components":       agent("purpose", "system.admissions"),
	} {
		code := stage.do(request{by: admin, operation: "registerEntry", body: wanted}, nil)
		if code != "invalid.request" {
			t.Errorf("%s: %q", name, code)
		}
	}
	tool := entry(registry.Tool, map[string]any{"subject": "mail"})
	code := stage.do(request{by: owner, operation: "registerEntry", body: tool}, nil)
	if code != "invalid.kind_not_enabled" {
		t.Errorf("a kind that is not switched on: %q", code)
	}
	if found := stage.Chain.Entries("k04.entry"); len(found) != 0 {
		t.Errorf("%d proofs without an entry", len(found))
	}
	stage.register(entry(registry.Skill, map[string]any{"subject": "write-letters", "purpose": "audit"}))
}

func TestOnlyWhoMayManageAnEntryRegistersIt(t *testing.T) {
	stage := start(t, nil)
	for who, want := range map[wire.Pseudonym]string{
		colleague: "forbidden.denied", auditor: "forbidden.denied", outsider: "forbidden.denied", deputy: "", admin: "",
	} {
		wanted := request{by: who, operation: "registerEntry", body: entry(registry.Agent, nil)}
		if code := stage.do(wanted, nil); code != want {
			t.Errorf("%s registers: %q", who, code)
		}
	}
	if found := stage.Chain.Entries("k04.entry"); len(found) != 2 {
		t.Errorf("%d proofs of two entries", len(found))
	}
}

func TestARepeatedRequestGetsTheFirstAnswer(t *testing.T) {
	stage := start(t, nil)
	wanted := request{by: owner, operation: "registerEntry", key: "first", body: entry(registry.Agent, nil)}
	var first, again registry.Entry
	stage.must(wanted, &first)
	stage.must(wanted, &again)
	if again != first || len(stage.Chain.Entries("k04.entry")) != 1 {
		t.Errorf("first %+v, again %+v", first, again)
	}
	wanted.body = entry(registry.Agent, map[string]any{"name": "Another one"})
	if code := stage.do(wanted, nil); code != "conflict.idempotency" {
		t.Errorf("another request with the key: %q", code)
	}
}

func TestOneActiveEntryStandsForASubject(t *testing.T) {
	stage := start(t, nil)
	codes := make(chan string, 8)
	var all sync.WaitGroup
	for range cap(codes) {
		all.Go(func() {
			codes <- stage.do(request{by: owner, operation: "registerEntry", body: model("large-3")}, nil)
		})
	}
	all.Wait()
	close(codes)
	count := map[string]int{}
	for code := range codes {
		count[code]++
	}
	if count[""] != 1 || count["conflict.subject_taken"] != cap(codes)-1 {
		t.Errorf("answers %v", count)
	}
	if found := stage.Chain.Entries("k04.entry"); len(found) != 1 {
		t.Errorf("%d proofs of one entry", len(found))
	}
	var found []registry.Entry
	stage.must(request{by: owner, operation: "listEntries", query: url.Values{"subject": {"large-3"}}}, &found)
	if len(found) != 1 {
		t.Fatalf("%d entries", len(found))
	}
	if code := stage.change(owner, found[0].ID, map[string]any{"state": "retired"}); code != "" {
		t.Fatal(code)
	}
	stage.register(model("large-3"))
}

func TestAChangeKeepsWhatItDoesNotName(t *testing.T) {
	stage := start(t, nil)
	made := stage.register(model("large-3"))
	changes := map[string]any{"name": "Large, version 3", "owner": colleague, "cost_ref": "k16-models"}
	if code := stage.change(deputy, made.ID, changes); code != "" {
		t.Fatal(code)
	}
	want := made
	want.Name, want.Owner, want.CostRef = "Large, version 3", colleague, "k16-models"
	var found registry.Entry
	stage.must(request{by: colleague, operation: "getEntry", entry: made.ID}, &found)
	if found != want {
		t.Errorf("entry %+v, not %+v", found, want)
	}
	if code := stage.change(deputy, made.ID, changes); code != "" || len(stage.Chain.Entries("k04.entry")) != 2 {
		t.Errorf("the same change again: %q, %d proofs", code, len(stage.Chain.Entries("k04.entry")))
	}
	if code := stage.change(deputy, made.ID, map[string]any{"purpose": "fun"}); code != "invalid.request" {
		t.Errorf("an unknown purpose: %q", code)
	}
}

func TestARetiredEntryStaysAsItIs(t *testing.T) {
	stage := start(t, nil)
	made := stage.register(entry(registry.Agent, nil))
	if code := stage.change(admin, made.ID, map[string]any{"state": "retired"}); code != "" {
		t.Fatal(code)
	}
	if code := stage.change(admin, made.ID, map[string]any{"name": "Back again"}); code != "conflict.state" {
		t.Errorf("a change after the end: %q", code)
	}
	proofs := stage.Chain.Entries("k04.entry")
	if len(proofs) != 2 || !strings.Contains(string(proofs[1].Fields), `"change":"retired"`) {
		t.Errorf("proofs %+v", proofs)
	}
}

func TestAnEntryThatSomebodyMayNotReadDoesNotExist(t *testing.T) {
	stage := start(t, nil)
	made := stage.register(entry(registry.Agent, nil))
	rename := map[string]any{"name": "Mine"}
	for _, who := range []wire.Pseudonym{colleague, outsider} {
		if code := stage.do(request{by: who, operation: "getEntry", entry: made.ID}, nil); code != "invalid.not_found" {
			t.Errorf("%s reads: %q", who, code)
		}
		if code := stage.change(who, made.ID, rename); code != "invalid.not_found" {
			t.Errorf("%s changes: %q", who, code)
		}
	}
	stage.must(request{by: auditor, operation: "getEntry", entry: made.ID}, nil)
	if code := stage.change(auditor, made.ID, rename); code != "forbidden.denied" {
		t.Errorf("an auditor changes: %q", code)
	}
	if code := stage.change(owner, wire.NewID(), rename); code != "invalid.not_found" {
		t.Errorf("an entry that is not there: %q", code)
	}
}

func TestAListHasOnlyWhatSomebodyMayRead(t *testing.T) {
	stage := start(t, nil)
	for index := range 5 {
		wanted := model(fmt.Sprintf("model-%d", index))
		wanted["name"] = fmt.Sprint(index)
		if index%2 == 1 {
			wanted["owner"], wanted["responsible"] = colleague, colleague
			stage.must(request{by: colleague, operation: "registerEntry", body: wanted}, nil)
			continue
		}
		stage.register(wanted)
	}
	shared := model("model-9")
	shared["name"], shared["area"] = "9", "installation"
	stage.register(shared)
	for who, want := range map[wire.Pseudonym]string{
		owner: "[0 2 4 9]", colleague: "[1 3]", auditor: "[0 1 2 3 4 9]", outsider: "[]",
	} {
		if found := fmt.Sprint(stage.list(request{by: who})); found != want {
			t.Errorf("%s sees %s, not %s", who, found, want)
		}
	}
	var page []registry.Entry
	stage.must(request{by: owner, operation: "listEntries", query: url.Values{"limit": {"2"}}}, &page)
	if len(page) != 2 || page[1].Name != "2" {
		t.Fatalf("first page %+v", page)
	}
	next := request{by: owner, query: url.Values{"limit": {"2"}, "after": {string(page[1].ID)}}}
	if found := fmt.Sprint(stage.list(next)); found != "[4 9]" {
		t.Errorf("second page %s", found)
	}
	mine := request{component: "k16", query: url.Values{"area": {"works"}, "owner": {string(colleague)}}}
	if found := fmt.Sprint(stage.list(mine)); found != "[1 3]" {
		t.Errorf("a component sees %s", found)
	}
}
