// Tests of the time until which every question has its end.

package postgres_test

import (
	"testing"
	"time"
)

func TestWhatIsSettledStaysSettled(t *testing.T) {
	stage := open(t)
	begin, err := stage.Settled(stage.ctx)
	if err != nil || time.Since(begin) > time.Minute {
		t.Fatalf("a new database begins with %s, %v", begin, err)
	}
	later := begin.Add(time.Hour)
	for _, until := range []time.Time{later, begin} {
		if err := stage.Settle(stage.ctx, until); err != nil {
			t.Fatal(err)
		}
		if got, err := stage.Settled(stage.ctx); err != nil || !got.Equal(later) {
			t.Errorf("after %s everything is settled until %s, %v", until, got, err)
		}
	}
}
