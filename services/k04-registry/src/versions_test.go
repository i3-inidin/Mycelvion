// Tests of versions with their database, the evidence chain and the events (K04 LLD 2.1 and 2.2).

package main

import (
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// members are those of a JSON object.
type members = map[string]any

// ofAgent returns the manifest of an agent with some members changed.
func ofAgent(changes members) members {
	made := members{
		"description": "Answers questions about orders", "instructions": "Answer from the sources only.",
		"models": []string{"large-3"}, "data_classes": []string{"internal"}, "autonomy": "assist",
		"rule_of_two": []string{"sensitive_data"},
	}
	maps.Copy(made, changes)
	return made
}

// ofWorkflow returns the manifest of a workflow with some members changed.
func ofWorkflow(changes members) members {
	made := members{
		"name": "onboarding", "version": "1.0.0", "purpose": "answer-question",
		"steps": []members{{"id": "pause", "kind": "wait", "duration": "P1D"}},
	}
	maps.Copy(made, changes)
	return made
}

// versionOf returns a request for a version with some members changed.
func versionOf(number string, manifest, changes members) members {
	made := members{"version": number, "manifest": manifest}
	maps.Copy(made, changes)
	return made
}

// addVersion registers a version and returns the code of an error.
func (s *stage) addVersion(by wire.Pseudonym, id wire.ID, wanted members) string {
	s.t.Helper()
	return s.do(request{by: by, operation: "registerVersion", entry: id, body: wanted}, nil)
}

func TestAVersionIsProvenAndNeverChanges(t *testing.T) {
	stage, listener := startWithEvents(t)
	agent := stage.register(entry(registry.Agent, nil))
	run := string(wire.NewID())
	wanted := versionOf("1.2.0", ofAgent(nil), members{
		"origin": "generated", "test_run": run, "change_note": "Knows orders",
	})
	var made, found registry.Version
	stage.must(request{by: deputy, operation: "registerVersion", entry: agent.ID, body: wanted}, &made)
	canonical, err := wire.Canonical(ofAgent(nil))
	if err != nil {
		t.Fatal(err)
	}
	hash := wire.SHA256(canonical)
	if made.Hash != hash || made.CreatedBy != deputy || made.Origin != registry.Generated {
		t.Errorf("version %+v", made)
	}
	stage.must(request{component: "k06", operation: "getVersion", entry: agent.ID, version: "1.2.0"}, &found)
	if string(found.Manifest) != string(canonical) || found.Hash != hash || found.Note != "Knows orders" {
		t.Errorf("read again %+v", found)
	}
	proof := stage.Chain.Entries("k04.entry")[1]
	want := fmt.Sprint(members{
		"entry": agent.ID, "kind": "agent", "subject": agent.ID, "area": "works", "change": "version_added",
		"risk_class": "limited", "purpose": "answer-question", "version": "1.2.0", "manifest_hash": hash,
		"origin": "generated", "test_run": run,
	})
	if text := fields(t, proof); text != want || proof.Principal != deputy {
		t.Errorf("proof of %s: %s", proof.Principal, text)
	}
	stage.wait("both events", func() bool { return len(listener.data(t)) == 2 })
	if data := listener.data(t)[1]; data["version"] != "1.2.0" || data["change"] != "version_added" {
		t.Errorf("event %v", data)
	}
	again := versionOf("1.2.0", ofAgent(members{"instructions": "Answer everything."}), nil)
	if code := stage.addVersion(owner, agent.ID, again); code != "conflict.version_exists" {
		t.Errorf("the same number again: %q", code)
	}
}

func TestVersionsComeNewestFirst(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, nil))
	for _, number := range []string{"1.0.0", "1.10.0", "1.9.3", "2.0.0", "1.9.12"} {
		if code := stage.addVersion(owner, agent.ID, versionOf(number, ofAgent(nil), nil)); code != "" {
			t.Fatalf("%s: %s", number, code)
		}
	}
	list := func(query url.Values) string {
		var found []registry.Version
		stage.must(request{by: auditor, operation: "listVersions", entry: agent.ID, query: query}, &found)
		numbers := make([]string, len(found))
		for index, one := range found {
			numbers[index] = one.Number.String()
		}
		return strings.Join(numbers, " ")
	}
	if found := list(nil); found != "2.0.0 1.10.0 1.9.12 1.9.3 1.0.0" {
		t.Errorf("all: %s", found)
	}
	if found := list(url.Values{"after": {"1.10.0"}, "limit": {"2"}}); found != "1.9.12 1.9.3" {
		t.Errorf("a page: %s", found)
	}
}

func TestAVersionThatDoesNotFitIsRefused(t *testing.T) {
	stage := start(t, map[string]string{"KINDS": "agent,model,workflow"})
	agent := stage.register(entry(registry.Agent, members{"risk_class": "minimal"})).ID
	flow := stage.register(entry(registry.Workflow, members{"subject": "onboarding"})).ID
	about := func(use string) members {
		return members{"people_related": true, "about_people": []string{use}}
	}
	for name, wrong := range map[string]struct {
		entry    wire.ID
		manifest members
		changes  members
		code     string
	}{
		"an unknown member":        {agent, ofAgent(members{"x": 1}), nil, "invalid.manifest"},
		"an unknown data class":    {agent, ofAgent(members{"data_classes": []string{"x"}}), nil, "invalid.manifest"},
		"an origin of an import":   {agent, ofAgent(nil), members{"origin": "marketplace"}, "invalid.request"},
		"no agent of the platform": {agent, ofAgent(nil), members{"origin": "external"}, "invalid.manifest"},
		"a risk class too low":     {agent, ofAgent(members{"organisational": true}), nil, "invalid.manifest"},
		"people in a low class":    {agent, ofAgent(about("absence")), nil, "invalid.manifest"},
		"ranking people":           {agent, ofAgent(about("ranking")), nil, "invalid.purpose"},
		"another name":             {flow, ofWorkflow(members{"name": "leaving"}), nil, "invalid.manifest"},
		"another version":          {flow, ofWorkflow(members{"version": "1.0.1"}), nil, "invalid.manifest"},
		"another purpose":          {flow, ofWorkflow(members{"purpose": "learn"}), nil, "invalid.manifest"},
	} {
		code := stage.addVersion(owner, wrong.entry, versionOf("1.0.0", wrong.manifest, wrong.changes))
		if code != wrong.code {
			t.Errorf("%s: %q", name, code)
		}
	}
	if refused := stage.Chain.Entries("system.refused"); len(refused) != 1 {
		t.Errorf("%d proofs that ranking people was refused", len(refused))
	}
	client := members{
		"description": "Assistant on the desk", "provider": "Example Inc.", "client_id": "desk",
		"tools": []string{"ask", "search"}, "data_classes": []string{"public"},
	}
	for name, right := range map[string]string{
		"an AI client": stage.addVersion(owner, agent, versionOf("1.0.0", client, members{"origin": "external"})),
		"a workflow":   stage.addVersion(owner, flow, versionOf("1.0.0", ofWorkflow(nil), nil)),
	} {
		if right != "" {
			t.Errorf("%s: %q", name, right)
		}
	}
}

func TestOnlyWhoMayManageAnEntryAddsVersions(t *testing.T) {
	stage := start(t, nil)
	agent := stage.register(entry(registry.Agent, nil))
	wanted := versionOf("1.0.0", ofAgent(nil), nil)
	for who, want := range map[wire.Pseudonym]string{
		colleague: "invalid.not_found", outsider: "invalid.not_found", auditor: "forbidden.denied",
	} {
		if code := stage.addVersion(who, agent.ID, wanted); code != want {
			t.Errorf("%s adds a version: %q", who, code)
		}
	}
	list := request{by: colleague, operation: "listVersions", entry: agent.ID}
	if code := stage.do(list, nil); code != "invalid.not_found" {
		t.Errorf("a colleague lists the versions: %q", code)
	}
	missing := request{by: owner, operation: "getVersion", entry: agent.ID, version: "1.0.0"}
	if code := stage.do(missing, nil); code != "invalid.not_found" {
		t.Errorf("a version that is not there: %q", code)
	}
	if code := stage.change(owner, agent.ID, members{"state": "retired"}); code != "" {
		t.Fatal(code)
	}
	if code := stage.addVersion(owner, agent.ID, wanted); code != "conflict.state" {
		t.Errorf("a version after the end: %q", code)
	}
}
