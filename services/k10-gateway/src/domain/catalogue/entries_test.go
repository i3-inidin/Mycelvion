package catalogue

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const person = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")

// price returns a price as an administrator gives it.
func price(cents float64) *float64 { return &cents }

func TestAProviderHasToFit(t *testing.T) {
	good := Provider{ID: "example", Family: "openai-compatible", Endpoint: "https://api.example.com/v1", Location: "eu"}
	if fault := good.fault(); fault != "" {
		t.Fatal(fault)
	}
	for name, spoil := range map[string]func(*Provider){
		"no host":                     func(p *Provider) { p.Endpoint = "https:///v1" },
		"another protocol":            func(p *Provider) { p.Endpoint = "http://api.example.com/v1" },
		"a user in the address":       func(p *Provider) { p.Endpoint = "https://somebody@api.example.com/v1" },
		"a query in the address":      func(p *Provider) { p.Endpoint = "https://api.example.com/v1?a=b" },
		"a family without credential": func(p *Provider) { p.Family = "anthropic" },
		"a program that is not local": func(p *Provider) { p.Program = "k10-vllm" },
		"a local one without program": func(p *Provider) { p.Location = "local" },
		"a program with a credential": func(p *Provider) {
			p.Program, p.Location, p.CredentialRef = "k10-vllm", "local", "secret/k10-adapter/example"
		},
	} {
		spoiled := good
		if spoil(&spoiled); spoiled.fault() == "" {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestOnlyAWithdrawalChangesNothingElse(t *testing.T) {
	before, after := 30, 30
	sold := Provider{ID: "example", Endpoint: "https://api.example.com/v1", RetentionDays: &before, Revision: 4}
	sold.State = Available
	gone := sold
	gone.State, gone.RetentionDays, gone.Revision, gone.EgressHosts = Withdrawn, &after, 0, []string{}
	if !sold.onlyWithdrawnBy(gone) {
		t.Error("a provider that is withdrawn counts as another one")
	}
	elsewhere := gone
	elsewhere.Endpoint = "https://api.example.org/v1"
	if sold.onlyWithdrawnBy(elsewhere) || sold.onlyWithdrawnBy(sold) || gone.onlyWithdrawnBy(sold) {
		t.Error("another address, no change, or the way back counts as a withdrawal")
	}

	measured := Model{
		ID: "example/large", Provider: "example", DataClasses: []string{"internal"}, State: Available,
		Quality: map[string]float64{"answer": 0.9}, Results: []Result{{Task: "answer", Score: 0.9}},
	}
	out := Model{ID: "example/large", Provider: "example", DataClasses: []string{"internal"}, State: Withdrawn}
	if !measured.onlyWithdrawnBy(out) {
		t.Error("a model that is withdrawn counts as another one")
	}
	out.DataClasses = []string{"internal", "confidential"}
	if measured.onlyWithdrawnBy(out) {
		t.Error("another data class counts as a withdrawal")
	}
}

func TestAModelHasToFit(t *testing.T) {
	good := Model{
		ID: "example/large", Provider: "example", Capabilities: []string{"text", "tools"},
		ContextWindow: 100_000, MaxOutputTokens: 8_000, Prices: Prices{OutputPerMTok: price(1_500)},
	}
	if fault := good.fault(); fault != "" {
		t.Fatal(fault)
	}
	for name, spoil := range map[string]func(*Model){
		"an id that means a provider":       func(m *Model) { m.ID = "provider:example" },
		"an answer longer than the window":  func(m *Model) { m.MaxOutputTokens = 200_000 },
		"text without a price":              func(m *Model) { m.Prices.OutputPerMTok = nil },
		"pictures without a price":          func(m *Model) { m.Capabilities = []string{"text", "image-out"} },
		"speech without a price per second": func(m *Model) { m.Capabilities = []string{"speech-in"} },
	} {
		spoiled := good
		if spoil(&spoiled); spoiled.fault() == "" {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestTheFieldThatMakesAnotherEntryHasAName(t *testing.T) {
	provider := Provider{ID: "example", Family: "mistral", Endpoint: "https://api.example.com/v1", Location: "eu"}
	rotated := provider
	rotated.CredentialRef, rotated.EgressHosts, rotated.State = "secret/k10-adapter/new", []string{"a"}, Withdrawn
	if field := replaced(provider.fixed(), rotated.fixed()); field != "" {
		t.Errorf("another credential changes %s", field)
	}
	for field, change := range map[string]func(*Provider){
		"endpoint": func(p *Provider) { p.Endpoint = "https://api.example.com/v2" },
		"program":  func(p *Provider) { p.Program = "k10-vllm" },
		"family":   func(p *Provider) { p.Family = "gemini" },
		"location": func(p *Provider) { p.Location = "eea" },
	} {
		next := provider
		if change(&next); replaced(provider.fixed(), next.fixed()) != field {
			t.Errorf("another %s is not seen", field)
		}
	}
	model := Model{ID: "example/large", Provider: "example", Version: "2026-10"}
	named := model
	named.ProviderModel, named.DataClasses = model.ID, []string{"public"}
	if field := replaced(model.fixed(), named.fixed()); field != "" {
		t.Errorf("the same name and other data classes change %s", field)
	}
	for field, change := range map[string]func(*Model){
		"provider":       func(m *Model) { m.Provider = "other" },
		"provider_model": func(m *Model) { m.ProviderModel = "larger" },
		"version":        func(m *Model) { m.Version = "2027-01" },
	} {
		next := model
		if change(&next); replaced(model.fixed(), next.fixed()) != field {
			t.Errorf("another %s is not seen", field)
		}
	}
}

func TestRulesHaveToFit(t *testing.T) {
	known := Names{Providers: []string{"example"}, Models: []string{"example/large"}}
	good := Rule{Area: "works", Task: "answer", Mode: "fixed:example/large", Allow: []string{"provider:example"}}
	if fault := (Rules{Area: "works", List: []Rule{good}}).fault(known); fault != "" {
		t.Fatal(fault)
	}
	for name, spoil := range map[string]func(*Rule){
		"another area":          func(r *Rule) { r.Area = "trade" },
		"a group and a person":  func(r *Rule) { r.Group, r.User = "g-1", person },
		"a mode nobody knows":   func(r *Rule) { r.Mode = "fixed:example/larg" },
		"a misspelt model":      func(r *Rule) { r.Deny = []string{"example/larg"} },
		"a misspelt provider":   func(r *Rule) { r.Allow = []string{"provider:exampel"} },
		"a provider as a model": func(r *Rule) { r.Allow = []string{"example"} },
	} {
		spoiled := good
		spoil(&spoiled)
		if (Rules{Area: "works", List: []Rule{good, spoiled}}).fault(known) == "" {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestResultsDecideTheState(t *testing.T) {
	model := Model{ID: "example/large"}
	if got := model.WithResults(nil); got.State != Measuring || len(got.Quality) != 0 {
		t.Errorf("without results %+v", got)
	}
	results := []Result{{Task: "answer", Score: 0.9}, {Task: "classify", Score: 0.7}}
	if got := model.WithResults(results); got.State != Available || got.Quality["classify"] != 0.7 {
		t.Errorf("with results %+v", got)
	}
	model.State = Withdrawn
	if got := model.WithResults(results); got.State != Withdrawn {
		t.Errorf("a withdrawn model is %s", got.State)
	}
}

func TestCostsAreRoundedUp(t *testing.T) {
	output := 1_500.0
	for _, test := range []struct {
		prices        Prices
		input, output int
		cost          float64
	}{
		{Prices{InputPerMTok: 300, OutputPerMTok: &output}, 1_000, 2_000, 3.3},
		{Prices{InputPerMTok: 300, OutputPerMTok: &output}, 1, 0, 0.0003},
		{Prices{InputPerMTok: 2}, 1, 0, 0.0001}, // a fiftieth of the smallest amount
		{Prices{InputPerMTok: 2}, 0, 5, 0},
		{Prices{}, 1_000, 1_000, 0},
	} {
		if cost := test.prices.Cost(test.input, test.output); cost != test.cost {
			t.Errorf("%d in and %d out cost %v, expected %v", test.input, test.output, cost, test.cost)
		}
	}
}
