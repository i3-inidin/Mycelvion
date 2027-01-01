package upkeep_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/upkeep"
)

// world has one test that runs, and everything else that the keeper needs.
type world struct {
	upkeep.Sessions
	sandbox.Runtime

	clock  time.Time
	halted *problem.Problem
	test   *session.Session
	since  time.Time
	gone   []string
	// left is the name of a sandbox that an ended session has left, and slow says that a call to the runtime
	// had no limit.
	left string
	slow bool
}

func (w *world) Check(callctx.Call) *problem.Problem { return w.halted }

func (w *world) Running(context.Context, session.Mode) ([]wire.ID, error) {
	return []wire.ID{w.test.ID}, nil
}

func (w *world) Due(context.Context, time.Time, int) ([]wire.ID, error) {
	return []wire.ID{w.test.ID}, nil
}

func (w *world) Change(
	_ context.Context, _ wire.ID, change func(changed *session.Session) error, _ ...session.Text,
) (*session.Session, error) {
	return w.test, change(w.test)
}

func (w *world) Close(ctx context.Context, work func(context.Context, session.Closing) error) (bool, error) {
	if w.left == "" {
		return false, nil
	}
	name := w.left
	w.left = ""
	return true, work(ctx, session.Closing{Kind: session.SandboxOpen, Name: name})
}

func (w *world) Open(context.Context) (time.Time, error) { return w.since, nil }

func (w *world) Forget(context.Context, session.Mode, time.Time, int) (int, error) {
	return 0, errors.New("not now")
}

func (w *world) Needed(_ context.Context, ids []wire.ID) ([]wire.ID, error) { return ids[:1], nil }

func (w *world) List(ctx context.Context) ([]string, error) {
	w.limited(ctx)
	return []string{string(w.test.ID), "of somebody else", string(wire.NewID())}, nil
}

func (w *world) End(ctx context.Context, name string) error {
	w.limited(ctx)
	w.gone = append(w.gone, name)
	return nil
}

// limited notes a call to the runtime that could last for ever.
func (w *world) limited(ctx context.Context) {
	if _, limited := ctx.Deadline(); !limited {
		w.slow = true
	}
}

// begin returns a keeper of a world with a test that may be silent for a minute.
func begin(t *testing.T) (*world, *upkeep.Keeper) {
	t.Helper()
	made := &world{clock: time.Date(2027, 3, 1, 8, 0, 0, 0, time.UTC)}
	test, err := session.New(session.Basis{
		ID: wire.NewID(), Mode: session.Test, Case: &session.Case{},
		Limits: session.Limits{Work: wire.Duration(time.Hour), Silence: wire.Duration(time.Minute)},
	}, marks.Set{}, made.clock)
	if err != nil {
		t.Fatal(err)
	}
	made.test = test
	return made, &upkeep.Keeper{
		Sessions: made, Halts: made, Rooms: made, Now: func() time.Time { return made.clock },
	}
}

func TestAnUnknownStateIsAHaltUnlessTheUnitHasJustBegun(t *testing.T) {
	catalogue := problem.Shared("k06")
	unknown, halted := catalogue.New("halted.halt_state"), catalogue.New("halted.halt")
	for name, test := range map[string]struct {
		said  []*problem.Problem
		every time.Duration
		ends  bool
	}{
		"nothing halts":               {[]*problem.Problem{nil, nil}, time.Second, false},
		"a halt":                      {[]*problem.Problem{halted}, time.Second, true},
		"no word of K14 yet":          {[]*problem.Problem{unknown, unknown}, time.Second, false},
		"still no word of K14":        {[]*problem.Problem{unknown, unknown}, 10 * time.Second, true},
		"K14 is away after some time": {[]*problem.Problem{nil, unknown}, time.Second, true},
	} {
		world, keeper := begin(t)
		for _, halted := range test.said {
			world.halted = halted
			if err := keeper.Watch(t.Context()); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			world.clock = world.clock.Add(test.every)
		}
		if ended := world.test.EndReason == session.Killed; ended != test.ends {
			t.Errorf("%s: killed is %v", name, ended)
		}
	}
}

func TestATestEndsWhenNobodyHearsOfIt(t *testing.T) {
	world, keeper := begin(t)
	world.clock = world.clock.Add(time.Minute)
	if err := keeper.Watch(t.Context()); err != nil || world.test.Error != "k06.unavailable.sandbox" {
		t.Errorf("%q, %v", world.test.Error, err)
	}
}

func TestSomethingThatStaysOpenIsReported(t *testing.T) {
	world, keeper := begin(t)
	if err := keeper.Waiting(); err != nil {
		t.Errorf("at the start: %v", err)
	}
	world.since = world.clock.Add(-2 * time.Minute)
	if err := keeper.Close(t.Context()); err != nil {
		t.Error(err)
	}
	if err := keeper.Waiting(); err == nil {
		t.Error("nobody hears that something is open")
	}
}

// A runtime that does not answer must not keep a halt from ending sessions.
func TestAHaltDoesNotWaitForTheRuntime(t *testing.T) {
	world, keeper := begin(t)
	world.left = "of an ended session"
	if err := keeper.Watch(t.Context()); err != nil || len(world.gone) != 0 {
		t.Errorf("%v, %v", world.gone, err)
	}
	if err := keeper.Close(t.Context()); err != nil || !slices.Equal(world.gone, []string{"of an ended session"}) {
		t.Errorf("%v, %v", world.gone, err)
	}
	if world.slow {
		t.Error("the runtime could take as long as it likes")
	}
}

func TestSandboxesWithoutASessionGo(t *testing.T) {
	world, keeper := begin(t)
	if err := keeper.Tidy(t.Context()); err == nil {
		t.Error("nobody hears that the old tests stay")
	}
	if len(world.gone) != 1 || slices.Contains(world.gone, string(world.test.ID)) ||
		slices.Contains(world.gone, "of somebody else") {
		t.Errorf("gone are %v", world.gone)
	}
	if world.slow {
		t.Error("the runtime could take as long as it likes")
	}
}
