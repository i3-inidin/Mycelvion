// Tests of the time until which every question has its end.

package postgres_test

import (
	"testing"
	"time"
)

func TestWhatIsSettledStaysSettled(t *testing.T) {
	stage := open(t)
	begin, now, err := stage.Settled(stage.ctx)
	if err != nil || now.Sub(begin).Round(time.Minute) != time.Hour {
		t.Fatalf("a new database begins with %s at %s, %v", begin, now, err)
	}
	later := begin.Add(time.Hour)
	for _, until := range []time.Time{later, begin} {
		if err := stage.Settle(stage.ctx, until); err != nil {
			t.Fatal(err)
		}
		if got, _, err := stage.Settled(stage.ctx); err != nil || !got.Equal(later) {
			t.Errorf("after %s everything is settled until %s, %v", until, got, err)
		}
	}
	for _, until := range []time.Time{begin, later} {
		if err := stage.Reset(stage.ctx, until); err != nil {
			t.Fatal(err)
		}
		if got, _, err := stage.Settled(stage.ctx); err != nil || !got.Equal(begin) {
			t.Errorf("set back to %s everything is settled until %s, %v", until, got, err)
		}
	}
}
