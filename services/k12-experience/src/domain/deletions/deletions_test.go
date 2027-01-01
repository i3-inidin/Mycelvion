package deletions_test

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
)

// at is a time on 14 January, or on another day of that month.
func at(day, hour int) time.Time { return time.Date(2026, 1, day, hour, 0, 0, 0, time.UTC) }

func TestAComparisonIsDueEveryNight(t *testing.T) {
	last := deletions.Comparison{Done: at(14, 12)}
	for _, each := range []struct {
		now       time.Time
		due, late bool
	}{
		{at(14, 23), false, false}, {at(15, 1), false, false}, {at(15, 2), true, false},
		{at(15, 23), true, false}, {at(16, 13), true, true},
	} {
		if last.Due(each.now) != each.due || last.Late(each.now) != each.late {
			t.Errorf("at %s: due %v, late %v", each.now, last.Due(each.now), last.Late(each.now))
		}
	}
	if (deletions.Comparison{Done: at(15, 2)}).Due(at(15, 3)) {
		t.Error("two comparisons in one night")
	}
}

// Every deletion is applied in two comparisons, and a restored log from its beginning.
func TestWhatIsAppliedAgain(t *testing.T) {
	state := deletions.Comparison{Done: at(14, 12)}
	for index, each := range []struct{ last, from int64 }{
		{5, 0}, {9, 0}, {12, 5}, {12, 9}, {7, 0}, {8, 7}, {11, 7},
	} {
		if from := state.From(each.last); from != each.from {
			t.Errorf("comparison %d applies everything after %d instead of %d", index, from, each.from)
		}
		state = state.Next(each.last, at(15, 2))
	}
}

func TestTheProofOfAStepIsAlwaysTheSame(t *testing.T) {
	object, records := wire.NewID(), []wire.ID{wire.NewID(), wire.NewID()}
	first := deletions.Proof(deletions.Original, object, records)
	again := deletions.Proof(deletions.Original, object, records)
	if again.Key != first.Key || deletions.Run(again) != deletions.Run(first) {
		t.Error("a repeat has an entry or a run of its own")
	}
	other := deletions.Proof(deletions.Original, object, records[:1])
	if other.Key == first.Key || deletions.Run(other) == deletions.Run(first) {
		t.Error("another step has the same entry or the same run")
	}
	for range 100 {
		run := deletions.Run(deletions.Left(wire.NewID()))
		if _, err := wire.ParseID(string(run)); err != nil {
			t.Fatal(err)
		}
	}
}
