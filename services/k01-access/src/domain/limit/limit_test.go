package limit_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
)

// counter counts without a clock, or fails.
type counter struct {
	counts  map[limit.Kind]int
	failure error
}

// Add implements limit.Counter.
func (c *counter) Add(_ context.Context, _ limit.Who, kind limit.Kind) (int, time.Duration, error) {
	if c.failure != nil {
		return 0, 0, c.failure
	}
	c.counts[kind]++
	return c.counts[kind], 20 * time.Second, nil
}

// Forget implements limit.Counter.
func (c *counter) Forget(context.Context) error { return c.failure }

func TestWhoHasHadEnoughWaitsForTheNextMinute(t *testing.T) {
	service := limit.New(&counter{counts: map[limit.Kind]int{}}, map[limit.Kind]int{limit.Calls: 2})
	for number, expected := range []time.Duration{0, 0, 20 * time.Second} {
		if wait, err := service.Take(t.Context(), limit.Who{}, limit.Calls); wait != expected || err != nil {
			t.Errorf("call %d waits for %s, %v", number+1, wait, err)
		}
	}
	if wait, err := service.Take(t.Context(), limit.Who{}, limit.Questions); wait == 0 || err != nil {
		t.Errorf("a kind without a limit waits for %s, %v", wait, err)
	}
}

func TestNobodyGoesOnUncounted(t *testing.T) {
	away := errors.New("the database does not answer")
	service := limit.New(&counter{failure: away}, map[limit.Kind]int{limit.Calls: 2})
	if _, err := service.Take(t.Context(), limit.Who{}, limit.Calls); !errors.Is(err, away) {
		t.Errorf("without a count the call gives %v", err)
	}
}
