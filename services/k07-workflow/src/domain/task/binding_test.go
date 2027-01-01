package task_test

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/task"
)

// normalised stands for the hash of the parameters that K11 gives.
var normalised = wire.SHA256([]byte("as K11 has normalised them"))

// sight is what the person sees for the task of the example.
func sight() task.Content {
	return task.Content{
		Shows: []task.Shown{
			{From: "inputs", Value: jsontext.Value(`{"count": 3}`)},
			{From: "ask", Value: jsontext.Value(`{"price_cents": 500}`)},
		},
		Preview: &task.Preview{
			Result: task.Allow, ActionType: "order.create", Tool: "shop-gateway@2.1.0", Target: "shop:orders",
			Parameters: jsontext.Value(`{"count":3}`), Hash: normalised,
		},
	}
}

// bind returns the binding of a task.
func bind(t *testing.T, about *task.Task, seen task.Content) wire.Hash {
	t.Helper()
	hash, err := about.Bind(seen)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestTheBindingHasItsForm(t *testing.T) {
	// Worked out by another program from the form in the contract.
	const expected = "sha256:0d9ea6b1faa897af25f02fa668f2c3aaeb603a030c1049a9801de47710e17514"
	if hash := bind(t, open(t), sight()); hash != expected {
		t.Errorf("the binding is %s", hash)
	}
}

func TestADecisionFitsNothingElse(t *testing.T) {
	first := bind(t, open(t), sight())
	const parts = "[inputs, outputs, preview]"
	for name, change := range map[string]func(about *task.Task, seen *task.Content){
		"another run":      func(about *task.Task, _ *task.Content) { about.Run = wire.NewID() },
		"another step":     func(about *task.Task, _ *task.Content) { about.Step = renamed(about.Step) },
		"other parts":      func(about *task.Task, _ *task.Content) { *about = *open(t, parts, "[inputs, outputs]") },
		"another input":    func(_ *task.Task, seen *task.Content) { seen.Shows[0].Value = jsontext.Value(`{}`) },
		"another output":   func(_ *task.Task, seen *task.Content) { seen.Shows[1].Value = jsontext.Value(`{}`) },
		"a step left out":  func(_ *task.Task, seen *task.Content) { seen.Absent = []string{"check"} },
		"other parameters": func(_ *task.Task, seen *task.Content) { seen.Preview.Hash = wire.SHA256(nil) },
		"another target":   func(_ *task.Task, seen *task.Content) { seen.Preview.Target = "shop:returns" },
		"another tool":     func(_ *task.Task, seen *task.Content) { seen.Preview.Tool = "other-gateway@2.1.0" },
		"another version":  func(_ *task.Task, seen *task.Content) { seen.Preview.Tool = "shop-gateway@2.2.0" },
	} {
		about, seen := open(t), sight()
		change(about, &seen)
		if bind(t, about, seen) == first {
			t.Errorf("%s has the same binding", name)
		}
	}
	bound := open(t, parts, "[definition]")
	changed := open(t, parts, "[definition]", "Have a look at them.", "Look.")
	if bind(t, bound, sight()) == bind(t, changed, sight()) {
		t.Error("another definition has the same binding")
	}
}

// renamed returns the same step under another ID.
func renamed(step *definition.Step) *definition.Step {
	other := *step
	other.ID = "again"
	return &other
}

func TestAPartThatIsMissingIsNeverLeftOut(t *testing.T) {
	for name, change := range map[string]func(about *task.Task, seen *task.Content){
		"the run":      func(about *task.Task, _ *task.Content) { about.Run = "" },
		"the inputs":   func(_ *task.Task, seen *task.Content) { seen.Shows = seen.Shows[1:] },
		"the outputs":  func(_ *task.Task, seen *task.Content) { seen.Shows = seen.Shows[:1] },
		"a value":      func(_ *task.Task, seen *task.Content) { seen.Shows[1].Value = nil },
		"the preview":  func(_ *task.Task, seen *task.Content) { seen.Preview = nil },
		"K11's answer": func(_ *task.Task, seen *task.Content) { seen.Preview.Hash = "" },
		"the version":  func(_ *task.Task, seen *task.Content) { seen.Preview.Tool = "shop-gateway" },
		"parameters":   func(_ *task.Task, seen *task.Content) { seen.Preview.Parameters = nil },
	} {
		about, seen := open(t), sight()
		change(about, &seen)
		if hash, err := about.Bind(seen); err == nil {
			t.Errorf("without %s the binding is %s", name, hash)
		}
	}
	plain := open(t, "binds_to: [inputs, outputs, preview], ", "")
	if hash, err := plain.Bind(task.Content{}); err != nil || hash != "" {
		t.Errorf("a decision that binds nothing: %s, %v", hash, err)
	}
}

func TestATaskSaysWhichStepTheRunHasGonePast(t *testing.T) {
	about := of(t, `
name: maybe-asked
version: 1.0.0
purpose: act-on-behalf
inputs: { ask: { type: boolean } }
steps:
  - { id: wanted, kind: condition, when: inputs.ask, then: answer, else: approve }
  - { id: answer, kind: agent, agent: a-7k2m9x4q8w1e6r5t3y0u2i7o9p, scopes: ["read:knowledge"],
      data_class: internal, input: "'Look'" }
  - id: approve
    kind: task
    title: Approve it
    assignee: { group: works }
    shows: [answer]
    decision: { binds_to: [outputs] }`)
	past, err := about.Shows(nil)
	if err != nil || len(past.Shows) != 0 || !slices.Equal(past.Absent, []string{"answer"}) {
		t.Fatalf("%+v, %v", past, err)
	}
	asked, err := about.Shows(map[string]task.Output{"answer": {Value: jsontext.Value(`"Yes."`)}})
	if err != nil || len(asked.Shows) != 1 || len(asked.Absent) != 0 {
		t.Fatalf("%+v, %v", asked, err)
	}
	if bind(t, about, past) == bind(t, about, asked) {
		t.Error("with and without the answer the binding is the same")
	}
}
