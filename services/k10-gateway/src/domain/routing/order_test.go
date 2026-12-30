// Tests of the order in which K10 tries the models.

package routing

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// Down and Latency implement Health.
func (w *world) Down(provider string) bool { return slices.Contains(w.down, provider) }

func (w *world) Latency(model string) time.Duration { return w.latency[model] }

// measured returns the catalogue of the tests with prices and scores for answers: the large model is
// the best, the one in the installation costs nothing, and the small one is cheap.
func measured(rules ...catalogue.Rule) *catalogue.View {
	view := shelf(rules...)
	for index := range view.Models {
		model := &view.Models[index]
		var output float64
		switch model.ID {
		case "large":
			model.Prices.InputPerMTok, output, model.Quality = 300, 1_500, map[string]float64{"answer": 0.9}
		case "small":
			model.Prices.InputPerMTok, output, model.Quality = 20, 100, map[string]float64{"answer": 0.7}
		case "home":
			model.Quality = map[string]float64{"answer": 0.8, "extract": 0.5}
		}
		model.Prices.OutputPerMTok = &output
	}
	return view
}

// routed returns the order of the candidates and the reasons against the others, as texts.
func routed(t *testing.T, known world, view *catalogue.View, call Call) (string, string, Route) {
	t.Helper()
	router := Router{Admissions: &known, Rights: &known, People: &known, Health: &known}
	route, err := router.Route(context.Background(), view, call)
	if err != nil {
		t.Fatal(err)
	}
	names, reasons := make([]string, len(route.Candidates)), make([]string, len(route.LeftOut))
	for index, candidate := range route.Candidates {
		names[index] = candidate.Model.ID
	}
	for index, each := range route.LeftOut {
		reasons[index] = each.Reason + ":" + each.Model
	}
	slices.Sort(reasons)
	return strings.Join(names, " "), strings.Join(reasons, " "), route
}

func TestTheModeDecidesTheOrder(t *testing.T) {
	floor := 0.75
	rule := func(mode, group string, person wire.Pseudonym) catalogue.Rule {
		return catalogue.Rule{Area: area, Group: group, User: person, Task: "answer", Mode: mode}
	}
	demanding := rule("cheapest", "", "")
	demanding.QualityFloor = &floor
	groups := world{groups: []string{"field"}}
	const vectors = "capability:vectors"
	for _, test := range []struct {
		name        string
		known       world
		rules       []catalogue.Rule
		task, hint  string
		order, left string
	}{
		{"the task type wants the best", world{}, nil, "answer", "", "large home small", vectors},
		{"the caller wants the cheapest", world{}, nil, "answer", "cheapest", "home small large", vectors},
		{
			"the area sets a floor", world{}, []catalogue.Rule{demanding}, "answer", "",
			"home large", vectors + " floor:small",
		},
		{
			"the floor holds for the best too", world{}, []catalogue.Rule{demanding}, "answer", "best",
			"large home", vectors + " floor:small",
		},
		{"another task type", world{}, nil, "extract", "", "home", vectors + " unmeasured:large unmeasured:small"},
		{"the area names a model", world{}, []catalogue.Rule{
			rule("fixed:small", "", ""),
		}, "answer", "", "small", ""},
		{"the person counts before the group", groups, []catalogue.Rule{
			rule("best", "", ""), rule("fixed:large", "field", ""), rule("fixed:home", "", anna),
		}, "answer", "", "home", ""},
		{"the group counts before the area", groups, []catalogue.Rule{
			rule("fixed:home", "", ""), rule("cheapest", "field", ""), rule("best", "field", ""),
		}, "answer", "", "home small large", vectors},
		{"a named model needs no score", world{}, nil, "extract", "fixed:large", "large", ""},
		{"but it needs the rest", world{denied: []string{"large"}}, nil, "answer", "fixed:large", "", "denied:large"},
		{"nobody knows the model", world{}, nil, "answer", "fixed:old", "", "unknown:old"},
	} {
		t.Run(test.name, func(t *testing.T) {
			call := Call{
				Task: test.task, Hint: test.hint, DataClass: "internal", Area: area, Person: anna,
				Input: 100, Output: 100,
			}
			order, left, route := routed(t, test.known, measured(test.rules...), call)
			if order != test.order || left != test.left || route.Rules != "works@3" {
				t.Errorf("order %q, left out %q by %s; expected %q and %q",
					order, left, route.Rules, test.order, test.left)
			}
			if order == "" && route.Refusal() != "forbidden.no_model" {
				t.Errorf("refused with %s", route.Refusal())
			}
		})
	}
}

func TestEqualModelsAreOrderedByTimeAndName(t *testing.T) {
	view := measured()
	for index := range view.Models {
		view.Models[index].Quality = map[string]float64{"answer": 0.8}
		view.Models[index].Prices = catalogue.Prices{InputPerMTok: 5}
	}
	call := Call{Task: "answer", DataClass: "internal", Area: area, Person: anna, Input: 100}
	if order, _, _ := routed(t, world{}, view, call); order != "home large small" {
		t.Errorf("by name: %s", order)
	}
	slow := world{latency: map[string]time.Duration{"home": 3 * time.Second, "large": time.Second}}
	if order, _, _ := routed(t, slow, view, call); order != "small large home" {
		t.Errorf("by time: %s", order)
	}
}

func TestAProviderThatIsDownIsNoCandidate(t *testing.T) {
	call := Call{
		Task: "answer", DataClass: "confidential", Area: area, Person: anna, Input: 1_000, Output: 2_000,
	}
	order, left, route := routed(t, world{down: []string{"union"}}, measured(), call)
	if order != "home" || left != "capability:vectors data_class:small health:large" || route.Candidates[0].Cost != 0 {
		t.Errorf("order %q, left out %q", order, left)
	}
	_, _, route = routed(t, world{down: []string{"union", "house"}}, measured(), call)
	if route.Refusal() != "unavailable.providers" {
		t.Errorf("refused with %s", route.Refusal())
	}
	_, _, route = routed(t, world{}, measured(), call)
	if cost := route.Candidates[0].Cost; cost < 3.29 || cost > 3.31 { // 1,000 in for 300 and 2,000 out for 1,500
		t.Errorf("the call costs %f cents at most", cost)
	}
}

func TestTokensAreEstimatedHigh(t *testing.T) {
	if got := Tokens(100, 2); got != 34+16 {
		t.Errorf("100 bytes in 2 messages are %d tokens", got)
	}
	if limits := LimitsOf("research"); limits.Whole != 3*time.Minute || limits.Output != 16_384 {
		t.Errorf("limits of research: %+v", limits)
	}
}
