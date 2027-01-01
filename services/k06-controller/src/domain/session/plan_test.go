// Tests of the plan of a session: what it may have, and every way a step can take.

package session_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// ranks are the data classes of the tests in their order.
type ranks []string

// Class implements marks.Classes.
func (r ranks) Class(id string) (catalogue.Class, bool) {
	place := slices.Index(r, id)
	return catalogue.Class{ID: id, Rank: place}, place >= 0
}

var (
	classes = ranks{"public", "internal", "confidential", "restricted"}
	failure = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("t.step"))}
)

// The steps of the tests: a model call, a retrieval and an action.
var (
	think = session.Item{
		Number: 1, Kind: session.Thinking, Class: "confidential", Scopes: []string{"read:knowledge"}, Estimate: 60,
		Object: session.Object{Crossing: "k10", Action: "model.use", Target: "k10:agent/confidential/default"},
	}
	read = session.Item{
		Number: 1, Kind: session.Reading, Class: "confidential", Scopes: []string{"read:knowledge"}, Estimate: 10,
		Object: session.Object{Crossing: "k09", Action: "retrieve", Target: "k09:knowledge"},
	}
	write = session.Item{
		Number: 1, Kind: session.Writing, Class: "internal", Scopes: []string{"write:calendar/self"}, Estimate: 60,
		Object: session.Object{Crossing: "k11", Action: "calendar.create", Target: "graph:calendar/self"},
	}
)

// planned returns a running session with a signed plan.
func planned(t *testing.T, items ...session.Item) *session.Session {
	t.Helper()
	made := running(t)
	file(t, made, items...)
	return made
}

// file lets a session file a plan, and returns its ID.
func file(t *testing.T, made *session.Session, items ...session.Item) wire.ID {
	t.Helper()
	must(t, propose(made, items...))
	id := wire.NewID()
	must(t, made.File(session.NewPlan(id, start.Add(20*time.Minute), items), start))
	return id
}

// propose asks for a plan.
func propose(made *session.Session, items ...session.Item) error {
	return made.Propose(items, classes, start, start.Add(time.Minute))
}

// use returns the call for a step of the plan, in its next attempt.
func use(made *session.Session, number int) session.Use {
	task := made.Plan.Tasks[number-1]
	attempt := task.Attempt
	if task.State == session.TaskReady {
		attempt++
	}
	return session.Use{
		Plan: made.Plan.ID, Number: number, Attempt: attempt,
		Kind: task.Kind, Object: task.Object, Class: task.Class,
	}
}

// enter begins the call for a step.
func enter(made *session.Session, call session.Use) error {
	return made.Enter(call, classes, start, start.Add(time.Minute))
}

// run carries out one call for a step.
func run(t *testing.T, made *session.Session, number int, outcome session.Outcome) {
	t.Helper()
	must(t, enter(made, use(made, number)))
	must(t, made.Settle(outcome, start.Add(time.Second)))
}

func TestWhatAPlanMayHave(t *testing.T) {
	change := func(item session.Item, change func(*session.Item)) session.Item {
		change(&item)
		return item
	}
	many := make([]session.Item, 11)
	for index := range many {
		many[index] = change(read, func(item *session.Item) { item.Number = index + 1 })
	}
	for name, test := range map[string]struct {
		items []session.Item
		err   error
	}{
		"steps of every kind": {items: []session.Item{
			think, change(read, func(item *session.Item) { item.Number = 2 }),
			change(write, func(item *session.Item) { item.Number = 3 }),
		}},
		"more steps than there are": {items: many, err: session.ErrUsedUp},
		"a gap in the numbers": {err: session.ErrPlan, items: []session.Item{
			change(read, func(item *session.Item) { item.Number = 2 }),
		}},
		"a wrong crossing": {err: session.ErrPlan, items: []session.Item{
			change(read, func(item *session.Item) { item.Crossing = "k10" }),
		}},
		"a tool that reads, outside of a test": {err: session.ErrNotBuilt, items: []session.Item{
			change(read, func(item *session.Item) { item.Crossing = "k11" }),
		}},
		"an unknown kind": {err: session.ErrPlan, items: []session.Item{
			change(read, func(item *session.Item) { item.Kind = "guess" }),
		}},
		"a kind without a way": {err: session.ErrNotBuilt, items: []session.Item{
			change(read, func(item *session.Item) { item.Kind, item.Crossing = session.Delivering, "k01" }),
		}},
		"a data class of others": {err: session.ErrPlan, items: []session.Item{
			change(read, func(item *session.Item) { item.Class = "restricted" }),
		}},
		"a scope of others": {err: session.ErrPlan, items: []session.Item{
			change(read, func(item *session.Item) { item.Scopes = []string{"read:mailbox/self"} }),
		}},
	} {
		if err := propose(running(t), test.items...); !errors.Is(err, test.err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	quiet := running(t, func(basis *session.Basis) { basis.Profile = []marks.Mark{marks.Sensitive} })
	var refusal *marks.Refusal
	if err := propose(quiet, write); !errors.As(err, &refusal) {
		t.Errorf("an effect outside of an agent that must not have one: %v", err)
	}
}

func TestStepsCountWhenTheyArePlanned(t *testing.T) {
	made := running(t)
	first := file(t, made, read)
	made.Take()
	next := file(t, made, think)
	want := []session.Closing{{Kind: session.PlanOpen, Name: string(first), Outcome: "closed"}}
	if closings := made.Take().Closings; made.Plan.ID != next || !slices.Equal(closings, want) {
		t.Errorf("%+v", closings)
	}
	made.Spent = 1_500_000
	left := made.Remaining()
	if left.Steps != 8 || left.Cost != 500_000 || !left.Ends.Equal(start.Add(work)) {
		t.Errorf("%+v", left)
	}
	made.Right.Ends, made.Spent = start.Add(time.Minute), 3_000_000
	if left = made.Remaining(); left.Cost != 0 || !left.Ends.Equal(start.Add(time.Minute)) {
		t.Errorf("%+v", left)
	}
}
