package upkeep_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/upkeep"
)

func TestWorkIsRepeatedUntilTheUnitEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		done := 0
		// It fails twice in a row and later once more.
		work := upkeep.Repeat(time.Second, slog.New(slog.NewTextHandler(&log, nil)), "expiry",
			func(context.Context) error {
				done++
				if done == 2 || done == 3 || done == 5 {
					return errors.New("no database")
				}
				return nil
			})
		ctx, cancel := context.WithCancel(t.Context())
		ended := make(chan error, 1)
		go func() { ended <- work(ctx) }()
		time.Sleep(6*time.Second + time.Millisecond)
		synctest.Wait()
		cancel()
		if err := <-ended; err != nil {
			t.Error(err)
		}
		if said := strings.Count(log.String(), "no database"); done != 6 || said != 2 {
			t.Errorf("done %d times, and the log says it %d times", done, said)
		}
	})
}
