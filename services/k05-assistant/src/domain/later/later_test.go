// Tests of jobs for a component that is not always there. The time in them is not that of the clock.

package later_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/later"
)

var (
	errAway  = errors.New("away")
	errWrong = errors.New("wrong")
)

// world has a line, and what it has given up.
type world struct {
	line *later.Line
	lost map[wire.ID]error
}

func open() *world {
	made := &world{lost: map[wire.ID]error{}}
	made.line = later.New(
		func(err error) bool { return errors.Is(err, errAway) },
		func(run wire.ID, err error) { made.lost[run] = err },
	)
	return made
}

// add adds a job that fails a number of times, and returns when it was tried.
func (w *world) add(run wire.ID, life time.Duration, err error, times int) *[]time.Duration {
	tried, begun := &[]time.Duration{}, time.Now()
	w.line.Add(later.Job{Run: run, Until: begun.Add(life), Do: func(context.Context) error {
		*tried = append(*tried, time.Since(begun))
		if len(*tried) <= times {
			return err
		}
		return nil
	}})
	return tried
}

// passes lets the line work for some time and then ends it.
func (w *world) passes(t *testing.T, span time.Duration) {
	t.Helper()
	ctx, end := context.WithTimeout(t.Context(), span)
	defer end()
	w.line.Run(ctx)
}

func TestAJobIsTriedUntilItSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := open()
		first, second := world.add("1", time.Hour, errAway, 2), world.add("2", time.Hour, nil, 0)
		fault := make(chan error, 1)
		time.AfterFunc(time.Second, func() { fault <- world.line.Fault() })
		world.passes(t, time.Minute)
		if err := <-fault; !errors.Is(err, errAway) {
			t.Errorf("after the first attempt the fault is %v", err)
		}
		if len(*first) != 3 || len(*second) != 1 || len(world.lost) != 0 || world.line.Fault() != nil {
			t.Errorf("tried at %v and %v, lost %v, %v", *first, *second, world.lost, world.line.Fault())
		}
	})
}

func TestAJobIsGivenUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world := open()
		wrong, late := world.add("1", time.Hour, errWrong, 9), world.add("2", 3*time.Second, errAway, 9)
		world.passes(t, time.Minute)
		if len(*wrong) != 1 || !errors.Is(world.lost["1"], errWrong) {
			t.Errorf("what cannot succeed is tried at %v, lost with %v", *wrong, world.lost["1"])
		}
		want := []time.Duration{0, 2 * time.Second, 4 * time.Second}
		if !slices.Equal(*late, want) || !errors.Is(world.lost["2"], errAway) {
			t.Errorf("what is too late is tried at %v, lost with %v", *late, world.lost["2"])
		}
	})
}

func TestALineHasAnEnd(t *testing.T) {
	world := open()
	for range 1000 {
		world.add("1", time.Hour, nil, 0)
	}
	if len(world.lost) != 0 {
		t.Errorf("lost are %v", world.lost)
	}
	world.add("2", time.Hour, nil, 0)
	if !errors.Is(world.lost["2"], later.ErrFull) {
		t.Errorf("the last one is lost with %v", world.lost["2"])
	}
}

func TestWhatIsLeftIsTriedOnceMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		world, begun := open(), time.Now()
		world.line.Add(later.Job{Run: "1", Until: begun.Add(time.Hour), Do: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		}})
		done := world.add("2", time.Hour, errAway, 0)
		world.passes(t, time.Second)
		if len(*done) != 1 || !errors.Is(world.lost["1"], context.DeadlineExceeded) || len(world.lost) != 1 {
			t.Errorf("done at %v, lost %v", *done, world.lost)
		}
		if took := time.Since(begun); took != 4*time.Second {
			t.Errorf("the end takes until %s", took)
		}
	})
}
