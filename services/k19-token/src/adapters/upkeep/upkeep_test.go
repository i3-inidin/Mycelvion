package upkeep_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/upkeep"
)

// keeper finds the evidence chain only at the third try.
type keeper struct {
	t     *testing.T
	tries atomic.Int32
}

// Check implements upkeep.Keeper.
func (k *keeper) Check(ctx context.Context) (bool, error) {
	if call, inRun := callctx.From(ctx); !inRun || call.Purpose != "system.revocations" {
		k.t.Errorf("the comparison runs as %+v", call)
	}
	if k.tries.Add(1) < 3 {
		return false, errors.New("no answer")
	}
	return true, nil
}

func TestTheLedgerIsComparedUntilThatSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		made := &keeper{t: t}
		work := upkeep.New(made, slog.New(slog.NewTextHandler(&log, nil)))
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- work.Run(ctx) }()

		time.Sleep(work.Pause + time.Second)
		synctest.Wait()
		if tries := made.tries.Load(); tries != 2 {
			t.Errorf("%d tries after one pause", tries)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		if tries := made.tries.Load(); tries != 3 || len(ended) > 0 {
			t.Errorf("%d tries, and the part of the unit has ended: %v", tries, len(ended) > 0)
		}
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
		if text := log.String(); strings.Count(text, "no answer") != 2 || !strings.Contains(text, "new epoch") {
			t.Errorf("the log says:\n%s", text)
		}
	})
}

func TestTheUnitCanEndBeforeTheLedgerIsCompared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- upkeep.New(&keeper{t: t}, slog.New(slog.DiscardHandler)).Run(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}
