// How calls are made at a known load, and what is made of their times.

package checks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// clerk returns a call that is answered after a time by somebody who does one thing after the other.
func clerk(takes time.Duration) func(context.Context) error {
	desk := make(chan struct{}, 1)
	return func(context.Context) error {
		desk <- struct{}{}
		time.Sleep(takes)
		<-desk
		return nil
	}
}

func TestACallCountsFromWhenItWasDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		quick := durations(steady(t.Context(), 20*time.Millisecond, time.Second, clerk(15*time.Millisecond)))
		if len(quick) != 50 || quick[0] != 15*time.Millisecond || quick[49] != 15*time.Millisecond {
			t.Errorf("a unit that is fast enough has these times: %s", quick)
		}
		// Every call waits 10 ms longer than the one before, although each takes the unit 30 ms only.
		slow := durations(steady(t.Context(), 20*time.Millisecond, time.Second, clerk(30*time.Millisecond)))
		if slow[0] != 30*time.Millisecond || slow[49] != 520*time.Millisecond {
			t.Errorf("a unit that is too slow has calls that take %s to %s", slow[0], slow[49])
		}
	})
}

func TestManyCallersAskAgainAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ask := func(context.Context) error { time.Sleep(10 * time.Millisecond); return nil }
		many := crowded(t.Context(), 4, time.Second, ask)
		got, err := newReading(many, many)
		if err != nil {
			t.Fatal(err)
		}
		if len(many) != 400 || got.perSecond != 400 {
			t.Errorf("%d answers, %.1f in a second, not 400", len(many), got.perSecond)
		}
	})
}

func TestACallerThatIsRefusedEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		many := crowded(t.Context(), 3, time.Second, func(context.Context) error { return errors.New("no") })
		if len(many) != 3 {
			t.Errorf("3 callers were refused %d times", len(many))
		}
	})
}

func TestARefusedCallIsNotLeftOut(t *testing.T) {
	outcomes := make([]outcome, 5)
	if err := refusals(outcomes); err != nil {
		t.Errorf("nobody was refused: %v", err)
	}
	outcomes[1].err, outcomes[4].err = errors.New("too many"), errors.New("too many")
	err := refusals(outcomes)
	if err == nil || !strings.Contains(err.Error(), "2 of 5") || !strings.Contains(err.Error(), "too many (2)") {
		t.Errorf("two of five calls were refused, but: %v", err)
	}
}

func TestNoCallHasNoReading(t *testing.T) {
	if _, err := newReading(nil, make([]outcome, 1)); err == nil {
		t.Error("no call at the fixed pace, and still a value")
	}
}

func TestAPercentileIsATimeThatACallTook(t *testing.T) {
	var took []time.Duration
	for number := range 1000 {
		took = append(took, time.Duration(number+1))
	}
	got := []time.Duration{
		percentile(took, 0.5), percentile(took, 0.95), percentile(took, 0.99), percentile(took[:1], 0.5),
	}
	if want := []time.Duration{500, 950, 990, 1}; !slices.Equal(got, want) {
		t.Errorf("got %v, not %v", got, want)
	}
}
