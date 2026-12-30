package parallel_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/parallel"
)

func TestEachDoesEverythingWithinItsLimit(t *testing.T) {
	var running, most, sum atomic.Int64
	err := parallel.Each(t.Context(), 20, 3, func(_ context.Context, index int) error {
		now := running.Add(1)
		defer running.Add(-1)
		for seen := most.Load(); now > seen && !most.CompareAndSwap(seen, now); seen = most.Load() {
		}
		sum.Add(int64(index))
		return nil
	})
	if err != nil || sum.Load() != 190 || most.Load() > 3 {
		t.Errorf("%v; the sum is %d, %d ran at a time", err, sum.Load(), most.Load())
	}
}

func TestTheFirstErrorEndsTheOthers(t *testing.T) {
	broken := errors.New("broken")
	err := parallel.Each(t.Context(), 3, 3, func(ctx context.Context, index int) error {
		if index == 1 {
			return broken
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, broken) {
		t.Errorf("the error is %v", err)
	}
}
