// Tests of the search with clocks that are wrong.

package lost_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/lost"
)

// The clock of the database alone is ahead. What is settled stays with what was read.
func TestAClockThatRunsAheadLeavesNothingOut(t *testing.T) {
	made := begun(t, 600)
	made.entries = made.entries[:3]
	if closed, _, err := made.round(); err != nil || !slices.Equal(closed, []string{"a"}) {
		t.Errorf("closed %v, %v", closed, err)
	}
	if !made.settled.Equal(after(11)) {
		t.Errorf("settled until %s", made.settled)
	}
}

// The clocks of the database and of K13 were ahead together, and somebody has corrected them. What begins then has an
// earlier time than what was settled before.
func TestWhatBeginsAfterACorrectionIsClosed(t *testing.T) {
	// So many minutes after the settled time the first round comes: long before that time, and shortly after it.
	for _, first := range []int{-500, 4} {
		made := begun(t, 600)
		made.entries = []entry{{place: "ahead", written: after(599)}, {place: "newest", written: after(600)}}
		finder := made.finder()
		if _, err := finder.Round(t.Context()); err != nil || !made.settled.Equal(after(600)) {
			t.Fatalf("settled until %s, %v", made.settled, err)
		}
		made.now = after(600 + first)
		made.entries = append(made.entries, entry{place: "later", written: made.now.Add(-5 * time.Minute)})
		_, err := finder.Round(t.Context())
		if !errors.Is(err, lost.ErrClock) || !errors.Is(finder.Fault(), lost.ErrClock) || made.reads != 1 {
			t.Errorf("a clock that has gone back: %v, %v, %d reads", err, finder.Fault(), made.reads)
		}
		made.now = made.now.Add(patience)
		found, err := finder.Round(t.Context())
		if err != nil || finder.Fault() != nil || !slices.Contains(places(found.Closed), "later") {
			t.Errorf("then %+v are lost, %v", found, err)
		}
		if until := made.now.Add(-patience); made.settled.After(until) {
			t.Errorf("at %s settled is %s", made.now, made.settled)
		}
	}
}

// A clock that goes back a little is no fault, and one that nobody can note stays one.
func TestTheClockOfTheDatabaseGoesBack(t *testing.T) {
	made := begun(t, 60)
	made.settled = after(61)
	if closed, _, err := made.round(); err != nil || closed != nil || made.reads != 0 {
		t.Errorf("after one minute back closed %v, %v, %d reads", closed, err, made.reads)
	}
	made.settled, made.faults["reset"] = after(63), errFault
	_, _, err := made.round()
	if !errors.Is(err, lost.ErrClock) || !errors.Is(err, errFault) || !made.settled.Equal(after(63)) {
		t.Errorf("without a store: %v, settled until %s", err, made.settled)
	}
}
