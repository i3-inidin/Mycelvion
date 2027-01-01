// Tests of the models that a caller may use (K10 LLD 3.1).

package main

import (
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// house returns the entry of a model server in the installation.
func house() catalogue.Provider {
	server := provider("house")
	server.Location, server.Program = "local", "k10-vllm"
	return server
}

// stock fills the catalogue: two models of a company, and two of a server in the installation. K04
// has admitted all of them, and K03 allows everybody to use them.
func (s *stage) stock() {
	s.t.Helper()
	home, vectors := model("home", "house"), model("vectors", "house")
	home.DataClasses = append(home.DataClasses, "restricted")
	vectors.Capabilities, vectors.DataClasses = []string{"embedding"}, home.DataClasses
	s.as("k01", administrator).add([]catalogue.Provider{provider("example"), house()},
		[]catalogue.Model{model("large", "example"), model("small", "example"), home, vectors})
	for _, model := range []string{"large", "small"} {
		s.registry.admit(model, "internal", "confidential")
	}
	s.registry.admit("vectors", vectors.DataClasses...)
	s.registry.admit("home", "internal", "restricted")
	s.Rules.Allow(func(trusttest.Asked) bool { return true })
}

// usable returns the models that K05 may use for the employee, or why K10 does not say.
func (s *stage) usable(task, class string) ([]string, string) {
	s.t.Helper()
	query := url.Values{"data_class": {class}}
	if task != "" {
		query.Set("task", task)
	}
	var found []struct {
		ID       string `json:"id"`
		Location string `json:"location"`
	}
	if _, code := s.as("k05", employee).call("listUsableModels", client.Input{Query: query}, &found); code != "" {
		return nil, code
	}
	names := make([]string, len(found))
	for index, model := range found {
		names[index] = model.ID + " " + model.Location
	}
	return names, ""
}

func TestACallerSeesTheModelsThatItMayUse(t *testing.T) {
	stage := start(t)
	if names, code := stage.usable("", "internal"); len(names) != 0 || code != "" {
		t.Errorf("without a catalogue: %v, %q", names, code)
	}
	stage.stock()
	stage.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Resource.ID != "small" })
	for _, test := range []struct {
		task, class string
		expected    []string
	}{
		{"", "internal", []string{"home local", "large eu", "vectors local"}},
		{"answer", "internal", []string{"home local", "large eu"}},
		{"answer", "confidential", []string{"large eu"}}, // the admission of home does not have it
		{"embed", "confidential", []string{"vectors local"}},
		{"answer", "restricted", []string{"home local"}},
		{"answer", "personal-special", []string{}},
	} {
		if names, code := stage.usable(test.task, test.class); code != "" || !slices.Equal(names, test.expected) {
			t.Errorf("%s, %s: %v, %q; expected %v", test.task, test.class, names, code, test.expected)
		}
	}
	asked := stage.Rules.Asked()
	last := asked[len(asked)-1]
	expected := decision.Question{Action: "model.use", DataClass: "restricted", Resource: decision.Resource{
		Type: "Model", ID: "home",
		Attributes: map[string]any{"data_classes": []any{"internal", "restricted"}, "location": "local"},
	}}
	if last.Subject != employee || last.Caller != "k10" || !reflect.DeepEqual(last.Question, expected) {
		t.Errorf("K03 was asked %+v", last)
	}
}

// K10 keeps the answer of K04, and drops it when K04 reports a change.
func TestAnAdmissionThatEndsCountsAtOnce(t *testing.T) {
	stage := start(t)
	stage.stock()
	for range 3 {
		if names, code := stage.usable("embed", "internal"); code != "" || len(names) != 1 {
			t.Fatalf("usable %v, %q", names, code)
		}
	}
	if stage.registry.questions() != 1 {
		t.Errorf("K04 was asked %d times", stage.registry.questions())
	}
	stage.registry.admit("vectors")
	stage.unit.Log.Attribute(t, "event transport connected", "")
	stage.revoked("vectors")
	for end := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		names, code := stage.usable("embed", "internal")
		if code == "" && len(names) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("still usable: %v, %q", names, code)
		}
	}
	if stage.registry.questions() != 2 {
		t.Errorf("K04 was asked %d times", stage.registry.questions())
	}
}

// Without the answer of a neighbour nobody learns of any model.
func TestWithoutItsNeighboursTheGatewayHalts(t *testing.T) {
	stage := start(t)
	stage.stock()
	ofGroup := catalogue.Rule{Area: area, Group: "g-field", Task: "answer", Allow: []string{"home"}}
	if _, code := stage.as("k01", administrator).call("replaceRoutingRules", client.Input{
		Query: url.Values{"area": {string(area)}}, Header: based(0), Body: []catalogue.Rule{ofGroup},
	}, nil); code != "" {
		t.Fatal(code)
	}
	if names, code := stage.usable("answer", "internal"); code != "" || !slices.Equal(names, []string{"home local"}) {
		t.Errorf("the rule for the group leaves %v, %q", names, code)
	}
	// K04 comes first: once it has answered, K10 need not ask again for a while.
	for _, neighbour := range []struct {
		name string
		fail func(string)
	}{{"K04", stage.registry.fail}, {"K03", stage.Rules.Fail}} {
		neighbour.fail("halted.provider")
		if names, code := stage.usable("embed", "internal"); code != "k10.halted.provider" {
			t.Errorf("without %s: %v, %q", neighbour.name, names, code)
		}
		neighbour.fail("")
	}
	if names, code := stage.usable("embed", "internal"); code != "" || len(names) != 1 {
		t.Errorf("afterwards: %v, %q", names, code)
	}
	stage.directory.fail("halted.halt")
	stranger := stage.as("k05", administrator)
	question := client.Input{Query: url.Values{"data_class": {"internal"}, "task": {"answer"}}}
	if _, code := stranger.call("listUsableModels", question, nil); code != "k10.halted.provider" {
		t.Errorf("without K02: %q", code)
	}
	stage.directory.fail("")
	if _, code := stranger.call("listUsableModels", question, nil); code != "k10.forbidden.denied" {
		t.Errorf("a person whom K02 does not know: %q", code)
	}
}
