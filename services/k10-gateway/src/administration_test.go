// Tests of the administration of the catalogue (K10 LLD 5.1).

package main

import (
	"net/url"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// provider returns the entry of a provider as an administrator sends it.
func provider(id string) catalogue.Provider {
	return catalogue.Provider{
		ID: id, Family: "openai-compatible", Endpoint: "https://" + id + ".example.com/v1", Location: "eu",
	}
}

// model returns the entry of a text model.
func model(id, provider string) catalogue.Model {
	output := 1500.0
	return catalogue.Model{
		ID: id, Provider: provider, Capabilities: []string{"text"}, ContextWindow: 100_000,
		MaxOutputTokens: 8_000, Prices: catalogue.Prices{InputPerMTok: 300, OutputPerMTok: &output},
		DataClasses: []string{"internal", "confidential"},
	}
}

// add adds entries and fails the test when one is refused.
func (c *caller) add(providers []catalogue.Provider, models []catalogue.Model) {
	c.stage.t.Helper()
	for _, entry := range providers {
		if _, code := c.call("addProvider", client.Input{Header: fresh(), Body: entry}, nil); code != "" {
			c.stage.t.Fatalf("provider %s: %s", entry.ID, code)
		}
	}
	for _, entry := range models {
		if _, code := c.call("addModel", client.Input{Header: fresh(), Body: entry}, nil); code != "" {
			c.stage.t.Fatalf("model %s: %s", entry.ID, code)
		}
	}
}

// proven are the fields of k10.catalogue.
type proven struct {
	Object   string    `json:"object"`
	ID       string    `json:"id"`
	Change   string    `json:"change"`
	Revision int       `json:"revision"`
	Hash     wire.Hash `json:"config_hash"`
}

func TestChangesOfTheCatalogueAreProvenAndTold(t *testing.T) {
	stage := start(t)
	k01 := stage.as("k01", administrator)
	request := client.Input{Header: fresh(), Body: provider("example")}
	for range 2 { // the second is a repeat of the first
		var added catalogue.Provider
		if _, code := k01.call("addProvider", request, &added); code != "" || added.Revision != 1 ||
			added.State != catalogue.Available {
			t.Fatalf("added %+v, %s", added, code)
		}
	}
	entry := stage.Chain.Only(t, "k10.catalogue")
	fields := decode[proven](t, entry.Fields)
	expected := proven{Object: "provider", ID: "example", Change: "added", Revision: 1, Hash: fields.Hash}
	if entry.Principal != administrator || fields != expected || fields.Hash == "" {
		t.Errorf("entry %+v, %+v", entry, fields)
	}
	k01.add(nil, []catalogue.Model{model("example/large", "example")})
	stage.expect("k10.provider.changed", "k10.model.changed")

	var models []catalogue.Model
	if _, code := k01.call("listModels", client.Input{}, &models); code != "" || len(models) != 1 ||
		models[0].State != catalogue.Measuring || *models[0].Prices.OutputPerMTok != 1500 {
		t.Errorf("models %+v, %s", models, code)
	}
	for component, operation := range map[string]string{"k16": "listModels", "k17": "listProviders"} {
		if _, code := stage.as(component, "").call(operation, client.Input{}, nil); code != "" {
			t.Errorf("%s of %s: %s", operation, component, code)
		}
	}
}

func TestAChangeIsBasedOnARevision(t *testing.T) {
	stage := start(t)
	k01 := stage.as("k01", administrator)
	k01.add([]catalogue.Provider{provider("example")}, []catalogue.Model{model("example/large", "example")})
	change := func(id string, revision int, entry catalogue.Model) string {
		t.Helper()
		_, code := k01.call("changeModel", client.Input{
			Path: map[string]string{"model": id}, Header: based(revision), Body: entry,
		}, nil)
		return code
	}
	next := model("example/large", "example")
	next.State = catalogue.Withdrawn
	for _, step := range []struct {
		name, id string
		revision int
		code     string
	}{
		{"withdraws a model", "example/large", 1, ""},
		{"is too late", "example/large", 1, "k10.conflict.revision"},
		{"names another model than the path", "example/other", 2, "k10.invalid.request"},
	} {
		if code := change(step.id, step.revision, next); code != step.code {
			t.Errorf("a change that %s: %q", step.name, code)
		}
	}
	if code := change("example/none", 1, model("example/none", "example")); code != "k10.invalid.not_found" {
		t.Errorf("a change of an unknown model: %q", code)
	}
	if _, code := k01.call("addModel", client.Input{Header: fresh(), Body: next}, nil); code != "k10.conflict.exists" {
		t.Errorf("the same model again: %q", code)
	}
	last := stage.Chain.Entries("k10.catalogue")
	if fields := decode[proven](t, last[len(last)-1].Fields); len(last) != 3 || fields.Change != "withdrawn" ||
		fields.Revision != 2 {
		t.Errorf("%d entries, the last is %+v", len(last), fields)
	}
}

func TestNothingChangesWithoutRightOrProof(t *testing.T) {
	stage := start(t)
	k01, stranger := stage.as("k01", administrator), stage.as("k01", employee)
	attempt := func(by *caller, entry catalogue.Provider) string {
		_, code := by.call("addProvider", client.Input{Header: fresh(), Body: entry}, nil)
		return code
	}
	if code := attempt(stranger, provider("example")); code != "k10.forbidden.denied" {
		t.Errorf("without the right: %q", code)
	}
	if _, code := stranger.call("listProviders", client.Input{}, nil); code != "k10.forbidden.denied" {
		t.Errorf("the view without the right: %q", code)
	}
	for _, operation := range []string{"listModels", "listProviders"} {
		if _, code := stage.as("k01", "").call(operation, client.Input{}, nil); code != "k10.forbidden.denied" {
			t.Errorf("%s of K01 without a person: %q", operation, code)
		}
	}
	unfit := provider("example")
	unfit.Family = "anthropic"
	if code := attempt(k01, unfit); code != "k10.invalid.request" {
		t.Errorf("a provider that lacks its credential: %q", code)
	}
	stage.Rules.Fail("halted.provider")
	if code := attempt(k01, provider("example")); code != "k10.halted.provider" {
		t.Errorf("without K03: %q", code)
	}
	stage.Rules.Fail("")
	stage.Chain.Fail("halted.provider")
	if code := attempt(k01, provider("example")); code != "k10.halted.evidence" {
		t.Errorf("without K13: %q", code)
	}
	stage.Chain.Fail("")
	var providers []catalogue.Provider
	if _, code := k01.call("listProviders", client.Input{}, &providers); code != "" || len(providers) != 0 {
		t.Errorf("providers %+v, %s", providers, code)
	}
	if entries := stage.Chain.Entries("k10.catalogue"); len(entries) != 0 {
		t.Errorf("%d changes in the evidence chain", len(entries))
	}
}

func TestTheRulesOfAnAreaChangeTogether(t *testing.T) {
	stage := start(t)
	k01 := stage.as("k01", administrator)
	k01.add([]catalogue.Provider{provider("example")}, []catalogue.Model{model("example/large", "example")})
	replace := func(of wire.Area, revision int, rules ...catalogue.Rule) (string, string) {
		t.Helper()
		output, code := k01.call("replaceRoutingRules", client.Input{
			Query: url.Values{"area": {string(of)}}, Header: based(revision), Body: rules,
		}, nil)
		if code != "" {
			return "", code
		}
		return output.Header.Get("ETag"), ""
	}
	fixed := catalogue.Rule{Area: area, Task: "answer", Mode: "fixed:example/large"}
	misspelt := catalogue.Rule{Area: area, Task: "answer", Deny: []string{"example/larg"}}
	elsewhere := catalogue.Rule{Area: "trade", Task: "answer"}
	for _, step := range []struct {
		name      string
		of        wire.Area
		revision  int
		rule      catalogue.Rule
		tag, code string
	}{
		{"the first ones", area, 0, fixed, `"1"`, ""},
		{"somebody else was faster", area, 0, fixed, "", "k10.conflict.revision"},
		{"a misspelt model", area, 1, misspelt, "", "k10.invalid.request"},
		{"a rule of another area", area, 1, elsewhere, "", "k10.invalid.request"},
		{"another area", "trade", 0, elsewhere, "", "k10.forbidden.denied"},
		{"the next ones", area, 1, fixed, `"2"`, ""},
	} {
		if tag, code := replace(step.of, step.revision, step.rule); tag != step.tag || code != step.code {
			t.Errorf("%s: %s, %q", step.name, tag, code)
		}
	}
	var rules []catalogue.Rule
	output, code := k01.call("listRoutingRules", client.Input{}, &rules)
	if code != "" || output.Header.Get("ETag") != `"2"` || len(rules) != 1 || rules[0].Mode != fixed.Mode {
		t.Errorf("rules %+v, %s", rules, code)
	}
	// The others hear of the two changes that took effect, and of nothing else.
	const changed = "k10.rules.changed"
	stage.expect("k10.provider.changed", "k10.model.changed", changed, changed)
	revision := 0
	for _, event := range stage.heard {
		if event.Type != changed {
			continue
		}
		revision++
		told := decode[struct {
			Area     wire.Area        `json:"area"`
			Revision int              `json:"revision"`
			Evidence wire.EvidenceRef `json:"evidence"`
		}](t, event.Data)
		if told.Area != area || told.Revision != revision || told.Evidence.Sequence == 0 {
			t.Errorf("the others heard %+v", told)
		}
	}
}

func TestQualityResultsDecideTheState(t *testing.T) {
	stage := start(t)
	k01, runner := stage.as("k01", administrator), stage.as("k10-quality-runner", "")
	first := model("example/large", "example")
	first.Version = "2026-10"
	k01.add([]catalogue.Provider{provider("example")}, []catalogue.Model{first})
	now := time.Now()
	record := func(version string, score float64, measured time.Time) (catalogue.Model, string) {
		t.Helper()
		var after catalogue.Model
		_, code := runner.call("recordQuality", client.Input{
			Path: map[string]string{"model": "example/large"}, Header: fresh(),
			Body: catalogue.Result{
				Version: version, Task: "answer", TestSet: "answer-de@3", Score: score, Cases: 40,
				MeasuredAt: wire.At(measured),
			},
		}, &after)
		return after, code
	}
	for _, step := range []struct {
		name, version string
		score         float64
		measured      time.Time
		code          string
	}{
		{"the first result", "2026-10", 0.8, now.Add(-time.Hour), ""},
		{"an older result", "2026-10", 0.9, now.Add(-2 * time.Hour), "k10.conflict.revision"},
		{"a result of another version", "2026-07", 0.9, now, "k10.conflict.revision"},
		{"a result from the future", "2026-10", 0.9, now.Add(time.Hour), "k10.invalid.request"},
		{"a newer result", "2026-10", 0.7, now, ""},
	} {
		after, code := record(step.version, step.score, step.measured)
		took := after.State == catalogue.Available && after.Quality["answer"] == step.score
		if code != step.code || took != (code == "") {
			t.Errorf("%s: %q, %+v", step.name, code, after)
		}
	}
	stage.expect("k10.provider.changed", "k10.model.changed",
		"k10.model.quality", "k10.model.changed", "k10.model.quality")
	var models []catalogue.Model
	if _, code := runner.call("listModels", client.Input{}, &models); code != "" || len(models) != 1 ||
		len(models[0].Results) != 1 || models[0].Results[0].Score != 0.7 {
		t.Errorf("the runner reads %+v (%s)", models, code)
	}

	// Whoever read the model before it was measured can still withdraw it.
	sold := first
	sold.State = catalogue.Withdrawn
	if _, code := k01.call("changeModel", client.Input{
		Path: map[string]string{"model": sold.ID}, Header: based(1), Body: sold,
	}, nil); code != "" {
		t.Errorf("a measured model cannot be withdrawn: %q", code)
	}
	// The next version is another entry, and what the first one has reached does not count for it.
	first.ID, first.ProviderModel, first.Version = "example/large-2027", "example/large", "2027-01"
	var next catalogue.Model
	if _, code := k01.call("addModel", client.Input{Header: fresh(), Body: first}, &next); code != "" ||
		next.State != catalogue.Measuring || len(next.Quality) != 0 {
		t.Errorf("a new version: %q, %+v", code, next)
	}
}
