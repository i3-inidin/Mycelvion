// Tests of work that no request asks for.

package schedule_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/schedule"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

const (
	pause    = 10 * time.Millisecond
	patience = 20 * time.Second
)

// gate is a halt that a test begins and ends. It counts how often somebody has asked while it was closed.
type gate struct {
	halted *problem.Problem
	closed atomic.Bool
	asked  atomic.Int32
}

// Check implements server.Gate.
func (g *gate) Check(callctx.Call) *problem.Problem {
	if !g.closed.Load() {
		return nil
	}
	g.asked.Add(1)
	return g.halted
}

// run starts a unit with work behind a gate.
func run(t *testing.T, closed bool, plan func(planned *schedule.Schedule)) *gate {
	t.Helper()
	made := &gate{halted: servicetest.Catalogue(t, "k05").New("halted.halt")}
	made.closed.Store(closed)
	_, err := unittest.Run(t, servicetest.New(t), "k05", nil, func(_ context.Context, base *unit.Base) error {
		plan(schedule.New(base, made))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// next waits for something that the work says.
func next[T any](t *testing.T, said <-chan T) (one T) {
	t.Helper()
	select {
	case one = <-said:
	case <-time.After(patience):
		t.Fatal("the work says nothing")
	}
	return one
}

func TestEveryRoundIsARunOfItsOwn(t *testing.T) {
	calls := make(chan callctx.Call)
	run(t, false, func(planned *schedule.Schedule) {
		planned.Repeat(schedule.Work{Name: "test", Purpose: "operations", Do: func(ctx context.Context) error {
			call, _ := callctx.From(ctx)
			select {
			case calls <- call:
			case <-ctx.Done():
			}
			return errors.New("the next round tries again")
		}}, pause)
	})
	first, second := next(t, calls), next(t, calls)
	if first.Purpose != "operations" || first.Token != nil || first.Run == second.Run {
		t.Errorf("the rounds are %+v and %+v", first, second)
	}
}

func TestAClosedGateStopsTheWork(t *testing.T) {
	begun, ended := make(chan struct{}, 1), make(chan error, 1)
	halts := run(t, true, func(planned *schedule.Schedule) {
		planned.Repeat(schedule.Work{Name: "test", Purpose: "operations", Do: func(ctx context.Context) error {
			begun <- struct{}{}
			<-ctx.Done()
			ended <- context.Cause(ctx)
			return nil
		}}, pause)
	})
	for end := time.Now().Add(patience); halts.asked.Load() < 3 && time.Now().Before(end); {
		time.Sleep(pause)
	}
	if len(begun) > 0 {
		t.Error("the work begins during a halt")
	}
	halts.closed.Store(false)
	next(t, begun)
	halts.closed.Store(true)
	if cause := next(t, ended); !errors.Is(cause, halts.halted) {
		t.Errorf("a halt ends the work with %v", cause)
	}
}

func TestWorkForTheStartEndsWithItsFirstSuccess(t *testing.T) {
	rounds := make(chan int, 10)
	run(t, false, func(planned *schedule.Schedule) {
		count := 0
		planned.Once(schedule.Work{Name: "test", Purpose: "operations", Do: func(context.Context) error {
			count++
			rounds <- count
			if count == 1 {
				return errors.New("not yet")
			}
			return nil
		}})
	})
	if first, second := next(t, rounds), next(t, rounds); first != 1 || second != 2 {
		t.Errorf("the rounds are %d and %d", first, second)
	}
	select {
	case more := <-rounds:
		t.Errorf("round %d comes after the success", more)
	case <-time.After(3 * time.Second):
	}
}
