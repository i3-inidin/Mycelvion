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

// keeper finds the evidence chain only at the third try, and the database only at the second cleaning.
type keeper struct {
	t            *testing.T
	tries, clean atomic.Int32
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

// Clean implements upkeep.Ledger.
func (k *keeper) Clean(context.Context) error {
	if k.clean.Add(1) < 2 {
		return errors.New("no database")
	}
	return nil
}

func TestTheLedgerIsComparedUntilThatSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		made := &keeper{t: t}
		work := upkeep.New(made, made, slog.New(slog.NewTextHandler(&log, nil)))
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- work.Run(ctx) }()

		time.Sleep(work.Pause + time.Second)
		synctest.Wait()
		if tries := made.tries.Load(); tries != 2 {
			t.Errorf("%d tries after one pause", tries)
		}
		// Every cleaning is an interval after the one before, and the first one after the comparison.
		time.Sleep(3 * work.Interval)
		synctest.Wait()
		if tries, clean := made.tries.Load(), made.clean.Load(); tries != 3 || clean != 2 || len(ended) > 0 {
			t.Errorf("%d tries, %d cleanings, and the part of the unit has ended: %v", tries, clean, len(ended) > 0)
		}
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
		text := log.String()
		if strings.Count(text, "no answer") != 2 || strings.Count(text, "no database") != 1 ||
			!strings.Contains(text, "new epoch") {
			t.Errorf("the log says:\n%s", text)
		}
	})
}

func TestTheUnitCanEndBeforeTheLedgerIsCompared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		made := &keeper{t: t}
		go func() { ended <- upkeep.New(made, made, slog.New(slog.DiscardHandler)).Run(ctx) }()
		synctest.Wait()
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
	})
}
