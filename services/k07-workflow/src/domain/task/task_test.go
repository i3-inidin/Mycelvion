package task_test

import (
	"encoding/json/jsontext"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/task"
)

// The people of the tests: whom the run belongs to, who has decided in it before, and somebody else.
const (
	starter wire.Pseudonym = "p-00000000000000000000000001"
	earlier wire.Pseudonym = "p-00000000000000000000000002"
	other   wire.Pseudonym = "p-00000000000000000000000003"
)

// thisRun is the run of the task.
const thisRun wire.ID = "0199a000-0000-7000-8000-000000000001"

var (
	now   = time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	bound = wire.SHA256([]byte("what the person sees"))
)

// open returns the task of the example with every kind of step, after some texts of it were changed.
func open(t *testing.T, changes ...string) *task.Task {
	t.Helper()
	text, err := os.ReadFile("../definition/testdata/every-kind.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return of(t, strings.NewReplacer(changes...).Replace(string(text)))
}

// of returns the task approve of a definition.
func of(t *testing.T, text string) *task.Task {
	t.Helper()
	manifest, err := definition.FromYAML([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	made, err := definition.Read(manifest)
	if err != nil {
		t.Fatal(err)
	}
	step, there := made.Step("approve")
	if !there {
		t.Fatal("the example has no task")
	}
	return &task.Task{
		Run: thisRun, Definition: made, Step: step, State: task.Open, Due: now.Add(time.Hour),
		Person: starter, Deciders: []wire.Pseudonym{earlier}, Binding: bound,
	}
}

// approved is what somebody says who has seen everything.
func approved() task.Result {
	return task.Result{
		Outcome: "approve", Reason: "It is needed.", Binding: bound, Values: jsontext.Value(`{"rating": 4}`),
	}
}

func TestSomebodyElseDecides(t *testing.T) {
	values, err := open(t).Complete(other, now, approved())
	if err != nil || values["rating"] != int64(4) {
		t.Errorf("%v, %v", values, err)
	}
}

func TestADecisionHasToFollowTheRules(t *testing.T) {
	for name, each := range map[string]struct {
		by     wire.Pseudonym
		change func(about *task.Task, said *task.Result)
		reason refusal.Reason
	}{
		"for oneself":       {starter, func(*task.Task, *task.Result) {}, refusal.FourEyes},
		"for a second time": {earlier, func(*task.Task, *task.Result) {}, refusal.FourEyes},
		"after somebody": {
			other, func(about *task.Task, _ *task.Result) { about.State = task.Done }, refusal.TaskDone,
		},
		"after its time": {
			other, func(about *task.Task, _ *task.Result) { about.State = task.TimedOut }, refusal.TaskEnded,
		},
		"after its run": {
			other, func(about *task.Task, _ *task.Result) { about.State = task.Cancelled }, refusal.TaskEnded,
		},
		"at the end of its time": {
			other, func(about *task.Task, _ *task.Result) { about.Due = now }, refusal.TaskEnded,
		},
		"about another content": {
			other, func(_ *task.Task, said *task.Result) { said.Binding = wire.SHA256(nil) }, refusal.BindingChanged,
		},
		"about nothing": {
			other, func(_ *task.Task, said *task.Result) { said.Binding = "" }, refusal.InvalidRequest,
		},
		"another outcome": {
			other, func(_ *task.Task, said *task.Result) { said.Outcome = "done" }, refusal.InvalidRequest,
		},
		"no reason": {other, func(_ *task.Task, said *task.Result) { said.Reason = " " }, refusal.InvalidRequest},
		"no rating": {other, func(_ *task.Task, said *task.Result) { said.Values = nil }, refusal.InvalidRequest},
	} {
		about, said := open(t, "four_eyes: true", "four_eyes: true, reason_required: true"), approved()
		each.change(about, &said)
		_, err := about.Complete(each.by, now, said)
		if refused, is := errors.AsType[*refusal.Refusal](err); !is || refused.Reason != each.reason {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// decides is the decision of the task in the example. Without it the task binds nothing.
const decides = "    decision: { binds_to: [inputs, outputs, preview], four_eyes: true }\n"

// Nobody who decides can do anything about a binding that K07 has lost, or has for a task that binds nothing.
func TestAWrongBindingIsAFault(t *testing.T) {
	lost, free := open(t), open(t, decides, "")
	lost.Binding = ""
	for name, about := range map[string]*task.Task{"without its binding": lost, "with one it cannot have": free} {
		said := approved()
		said.Binding = about.Binding
		_, err := about.Complete(other, now, said)
		if _, refused := errors.AsType[*refusal.Refusal](err); err == nil || refused {
			t.Errorf("a task %s: %v", name, err)
		}
	}
}

func TestATaskWithoutADecisionIsForEverybody(t *testing.T) {
	about, said := open(t, decides, ""), approved()
	about.Due, about.Binding = time.Time{}, ""
	_, err := about.Complete(starter, now, said)
	if refused, is := errors.AsType[*refusal.Refusal](err); !is || refused.Reason != refusal.InvalidRequest {
		t.Errorf("with a binding that the task does not have: %v", err)
	}
	said.Binding, said.Reason = "", ""
	if _, err := about.Complete(starter, now, said); err != nil {
		t.Error(err)
	}
}

func TestATaskShowsEverythingThatBelongsToIt(t *testing.T) {
	outputs := map[string]task.Output{
		"inputs": {Value: jsontext.Value(`{"count":3}`)},
		"ask":    {Value: jsontext.Value(`{"price_cents":500}`), Flags: task.Flags{UntrustedInput: true}},
	}
	content, err := open(t).Shows(outputs)
	if err != nil || len(content.Shows) != 2 || len(content.Absent) != 0 {
		t.Fatalf("%+v, %v", content, err)
	}
	shown := content.Shows
	if shown[0].From != "inputs" || shown[0].Fields["wish"].Title != "What it is for" || shown[0].Flags.UntrustedInput {
		t.Errorf("first %+v", shown[0])
	}
	if shown[1].From != "ask" || shown[1].Fields["price_cents"].Type != "integer" || !shown[1].Flags.UntrustedInput ||
		!slices.Equal(shown[1].Value, outputs["ask"].Value) {
		t.Errorf("then %+v", shown[1])
	}
	delete(outputs, "ask")
	if content, err := open(t).Shows(outputs); err == nil {
		t.Errorf("an output is missing, and the task shows %+v", content)
	}
}
