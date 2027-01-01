// Tests of the choice of models: who is a candidate, why the others are not, and that nobody is asked
// more than needed.

package routing

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

const (
	anna = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	ben  = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	area = wire.Area("works")
)

var allClasses = []string{"public", "internal", "confidential", "restricted", "personal-special"}

// shelf returns a catalogue: a small and a large model of companies, one for vectors, one in the
// installation, and two that nobody may use any more.
func shelf(rules ...catalogue.Rule) *catalogue.View {
	return &catalogue.View{
		Providers: []catalogue.Provider{
			{ID: "abroad", Location: "other"}, {ID: "union", Location: "eu"},
			{ID: "house", Location: "local", Program: "k10-vllm"}, {ID: "outside", Location: "local"},
			{ID: "gone", Location: "eu", State: catalogue.Withdrawn},
		},
		Models: []catalogue.Model{
			{
				ID: "small", Provider: "abroad", ContextWindow: 8_000, MaxOutputTokens: 2_000,
				Capabilities: []string{"text"}, DataClasses: allClasses[:2],
			},
			{
				ID: "large", Provider: "union", ContextWindow: 100_000, MaxOutputTokens: 8_000,
				Capabilities: []string{"text", "tools"}, DataClasses: allClasses[:3],
			},
			{
				ID: "vectors", Provider: "union", ContextWindow: 8_000,
				Capabilities: []string{"embedding"}, DataClasses: allClasses[:3],
			},
			{
				ID: "home", Provider: "house", ContextWindow: 32_000,
				Capabilities: []string{"text"}, DataClasses: allClasses,
			},
			{ID: "old", Provider: "union", Capabilities: []string{"text"}, State: catalogue.Withdrawn},
			{ID: "orphan", Provider: "gone", Capabilities: []string{"text"}},
			{ID: "stray", Provider: "outside", Capabilities: []string{"text"}},
		},
		Rules: catalogue.Rules{Area: area, Revision: 3, List: rules},
	}
}

// world is what K02, K03 and K04 know in a test. It notes who was asked about what.
type world struct {
	// limits are the data classes that the admission of a model names; without an entry there are all.
	limits     map[string][]string
	unadmitted []string
	denied     []string
	groups     []string
	fails      string
	asked      []string
	// down are the providers that do not work, and latency is how long the models take.
	down    []string
	latency map[string]time.Duration
}

var errAway = errors.New("away")

// ask notes a question.
func (w *world) ask(whom string, about ...string) error {
	w.asked = append(w.asked, whom+":"+strings.Join(about, ","))
	if w.fails == whom {
		return errAway
	}
	return nil
}

// Of implements Admissions.
func (w *world) Of(_ context.Context, _ wire.Area, models []string) ([]Admission, error) {
	answers := make([]Admission, len(models))
	for index, model := range models {
		limits, limited := w.limits[model]
		if !limited {
			limits = allClasses
		}
		answers[index] = Admission{Admitted: !slices.Contains(w.unadmitted, model), DataClasses: limits}
	}
	return answers, w.ask("k04", models...)
}

// MayUse implements Rights.
func (w *world) MayUse(_ context.Context, call Call, offers []Offer) ([]bool, error) {
	allowed, about := make([]bool, len(offers)), make([]string, len(offers))
	for index, offer := range offers {
		allowed[index] = !slices.Contains(w.denied, offer.Model.ID)
		about[index] = offer.Model.ID + "=" + strings.Join(offer.DataClasses, "+")
	}
	return allowed, w.ask("k03 "+call.DataClass, about...)
}

// Groups implements People.
func (w *world) Groups(_ context.Context, person wire.Pseudonym) ([]string, error) {
	return w.groups, w.ask("k02", string(person))
}

// usable returns the models that may take a call and those that may not, as texts.
func (w *world) usable(view *catalogue.View, call Call) (string, string, error) {
	router := Router{Admissions: w, Rights: w, People: w}
	offers, left, err := router.Usable(context.Background(), view, call)
	names, reasons := make([]string, len(offers)), make([]string, len(left))
	for index, offer := range offers {
		names[index] = offer.Model.ID
	}
	for index, each := range left {
		reasons[index] = each.Reason + ":" + each.Model
	}
	slices.Sort(reasons)
	return strings.Join(names, " "), strings.Join(reasons, " "), err
}

func TestWhichModelsMayTakeACall(t *testing.T) {
	answer := Call{Task: "answer", DataClass: "internal", Area: area, Person: anna, Input: 1_000, Output: 1_000}
	with := func(change func(*Call)) Call {
		changed := answer
		change(&changed)
		return changed
	}
	for _, test := range []struct {
		name         string
		call         Call
		world        world
		usable, left string
	}{
		{"everything fits", answer, world{}, "small large home", "capability:vectors"},
		{
			"it proposes tools", with(func(c *Call) { c.Features = []string{"tools"} }), world{},
			"large", "capability:home capability:small capability:vectors",
		},
		{
			"a long answer", with(func(c *Call) { c.Output = 4_000 }), world{},
			"large home", "capability:vectors context:small",
		},
		{
			"a long question", with(func(c *Call) { c.Input = 31_500 }), world{},
			"large", "capability:vectors context:home context:small",
		},
		{
			"vectors", with(func(c *Call) { c.Task, c.Output = "embed", 0 }), world{},
			"vectors", "capability:home capability:large capability:small",
		},
		{
			"many short texts for vectors",
			with(func(c *Call) { c.Task, c.Input, c.Output, c.Longest = "embed", 50_000, 0, 100 }), world{},
			"vectors", "capability:home capability:large capability:small",
		},
		{"any task", with(func(c *Call) { c.Task = "" }), world{}, "small large vectors home", ""},
		{
			"a class that few may have", with(func(c *Call) { c.DataClass = "restricted" }), world{},
			"home", "capability:vectors data_class:large data_class:small",
		},
		{
			"no admission", answer, world{unadmitted: []string{"large"}},
			"small home", "admission:large capability:vectors",
		},
		{
			"a narrower admission", answer, world{limits: map[string][]string{"home": {"public"}, "small": nil}},
			"large", "capability:vectors data_class:home data_class:small",
		},
		{"K03 denies", answer, world{denied: []string{"home"}}, "small large", "capability:vectors denied:home"},
	} {
		t.Run(test.name, func(t *testing.T) {
			usable, left, err := test.world.usable(shelf(), test.call)
			if err != nil || usable != test.usable || left != test.left {
				t.Errorf("usable %q, left out %q, %v; expected %q and %q", usable, left, err, test.usable, test.left)
			}
		})
	}
}

func TestRulesNarrowTheChoice(t *testing.T) {
	call := Call{Task: "answer", DataClass: "internal", Area: area, Person: anna}
	allow := func(models ...string) catalogue.Rule {
		return catalogue.Rule{Area: area, Task: "answer", Allow: models}
	}
	deny := func(models ...string) catalogue.Rule {
		return catalogue.Rule{Area: area, Task: "answer", Deny: models}
	}
	of := func(rule catalogue.Rule, group string, person wire.Pseudonym) catalogue.Rule {
		rule.Group, rule.User = group, person
		return rule
	}
	elsewhere := allow("home")
	elsewhere.Task = "classify"
	for _, test := range []struct {
		name   string
		rules  []catalogue.Rule
		usable string
		asked  bool
	}{
		{"a provider is allowed", []catalogue.Rule{allow("provider:union")}, "large", false},
		{"a provider is denied", []catalogue.Rule{deny("provider:union")}, "small home", false},
		{"nothing is allowed", []catalogue.Rule{allow([]string{}...)}, "", false},
		{"denied although allowed", []catalogue.Rule{allow("small", "home"), deny("home")}, "small", false},
		{"another task", []catalogue.Rule{elsewhere}, "small large home", false},
		{"for all and the person", []catalogue.Rule{
			allow("small", "large"), of(allow("large", "home"), "", anna),
		}, "large", false},
		{"for somebody else", []catalogue.Rule{of(allow("home"), "", ben)}, "small large home", false},
		{"for a group of the person", []catalogue.Rule{of(allow("home"), "field", "")}, "home", true},
		{"for another group", []catalogue.Rule{of(allow("home"), "office", "")}, "small large home", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			known := world{groups: []string{"field"}}
			usable, _, err := known.usable(shelf(test.rules...), call)
			if err != nil || usable != test.usable {
				t.Errorf("usable %q, %v; expected %q", usable, err, test.usable)
			}
			if asked := slices.Contains(known.asked, "k02:"+string(anna)); asked != test.asked {
				t.Errorf("asked %v", known.asked)
			}
		})
	}
}

// Who is asked learns no more than needed: K03 only about models that are still possible, with the
// data classes that are left.
func TestNobodyIsAskedInVain(t *testing.T) {
	call := Call{Task: "answer", DataClass: "confidential", Area: area, Person: anna}
	known := world{limits: map[string][]string{"large": {"internal", "confidential"}}}
	if _, _, err := known.usable(shelf(), call); err != nil {
		t.Fatal(err)
	}
	expected := []string{
		"k04:small,large,home",
		"k03 confidential:large=internal+confidential,home=" + strings.Join(allClasses, "+"),
	}
	if !slices.Equal(known.asked, expected) {
		t.Errorf("asked %v, expected %v", known.asked, expected)
	}
	call.Task = "speak"
	known.asked = nil
	if usable, _, err := known.usable(shelf(), call); err != nil || usable != "" || len(known.asked) != 0 {
		t.Errorf("usable %q, asked %v, %v", usable, known.asked, err)
	}
}

func TestWithoutAnAnswerThereIsNoCandidate(t *testing.T) {
	ofGroup := catalogue.Rule{Area: area, Group: "field", Task: "answer", Mode: "best"}
	for _, whom := range []string{"k02", "k04", "k03 internal"} {
		away := world{fails: whom}
		usable, left, err := away.usable(shelf(ofGroup), Call{Task: "answer", DataClass: "internal", Person: anna})
		if !errors.Is(err, errAway) || usable != "" || left != "" {
			t.Errorf("without %s: usable %q, left out %q, %v", whom, usable, left, err)
		}
	}
}
