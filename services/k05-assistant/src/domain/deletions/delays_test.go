// Tests of the answers that could not be changed, and of what the health report says meanwhile.

package deletions_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// rounds returns what makes the next round of a comparison after some time, and checks its end and what it tried.
func (s *shop) rounds(t *testing.T, pause time.Duration) func(later time.Duration, fails error, tried ...wire.ID) {
	comparison, now := deletions.NewComparison(s, s, s, passing, pause), time.Now()
	comparison.Now = func() time.Time { return now }
	return func(later time.Duration, fails error, tried ...wire.ID) {
		t.Helper()
		now, s.tried = now.Add(later), nil
		if err := comparison.Round(t.Context()); !errors.Is(err, fails) || !errors.Is(comparison.Fault(), fails) {
			t.Errorf("the round ends with %v, and the notice is %v", err, comparison.Fault())
		}
		if !slices.Equal(s.tried, tried) {
			t.Errorf("tried are %v, not %v", s.tried, tried)
		}
	}
}

func TestOnlyStuckAnswersAreTriedAgain(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, stuck: []wire.ID{"1", "2", "3", "4", "5"}, kept: [][]deletions.Quoting{
		{answer("1", "a"), answer("2", "a"), answer("3", "a"), answer("4", "a"), answer("5", "a")},
		{answer("6", "a"), answer("7", "b")},
	}}
	round := shop.rounds(t, 5*time.Minute)
	round(0, errStuck, "1", "2", "3", "4", "5", "6")
	round(time.Second, errStuck)
	shop.stuck = []wire.ID{"1"}
	round(time.Minute, errStuck, "1", "2", "3", "4", "5")
	round(time.Minute, errStuck)
	round(time.Minute, errStuck, "1")
	round(time.Minute, errStuck)
	// Then it is time for everything, but the others are as they should be.
	round(time.Minute, errStuck, "1")
	shop.stuck = nil
	round(5*time.Minute, nil, "1")
	round(4*time.Minute, nil)
	if len(shop.entries) != 6 {
		t.Errorf("the chain has %q", shop.entries)
	}
}

func TestANewFailureDoesNotWaitAsLongAsAnOldOne(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, stuck: []wire.ID{"1", "2"}, kept: one(answer("1", "a"), answer("2", "b"))}
	round := shop.rounds(t, 5*time.Minute)
	round(0, errStuck, "1")
	round(time.Minute, errStuck, "1")
	round(2*time.Minute, errStuck, "1")
	shop.unknown = []wire.ID{"a", "b"}
	round(2*time.Minute, errStuck, "1", "2")
	round(time.Minute, errStuck, "2")
	// An answer that is gone is no fault any more after the next comparison.
	shop.kept = one(answer("2", "b"))
	shop.stuck = nil
	round(4*time.Minute, nil, "2")
}

func TestAnAnswerThatSomebodyElseHasIsNoFault(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, busy: []wire.ID{"1"}, kept: one(answer("1", "a"))}
	round := shop.rounds(t, time.Hour)
	round(0, nil, "1")
	round(time.Second, nil)
	round(time.Minute, nil, "1")
	round(time.Minute, nil, "1")
	shop.busy = nil
	round(time.Minute, nil, "1")
	round(time.Minute, nil)
	if want := []string{"talk withheld [a] 1"}; !slices.Equal(shop.entries, want) {
		t.Errorf("the chain has %q", shop.entries)
	}
}

func TestTheHealthReportKnowsHowFarTheFirstComparisonIs(t *testing.T) {
	before := answer("1", "a")
	before.Withheld = []wire.ID{"a"}
	shop := &shop{unknown: []wire.ID{"a", "b"}, kept: [][]deletions.Quoting{
		{before, answer("2", "b")}, {answer("3", "c")},
	}}
	comparison := shop.comparison()
	if comparison.Fault() == nil {
		t.Error("before the first comparison there is no notice")
	}
	var seen []string
	shop.asking = func() {
		if comparison.Fault() == nil {
			t.Error("during the first comparison there is no notice")
		}
		seen = append(seen, comparison.Missing().Error())
	}
	if err := comparison.Round(t.Context()); err != nil || comparison.Fault() != nil {
		t.Errorf("the comparison ends with %v, and the notice is %v", err, comparison.Fault())
	}
	if len(seen) != 2 || !strings.Contains(seen[0], "in 1 answers") || !strings.Contains(seen[1], "in 2 answers") {
		t.Errorf("meanwhile the notices are %q", seen)
	}
}

func TestTheCleanerTriesABrokenAnswerLessAndLessOften(t *testing.T) {
	world := &world{log: []wire.ID{"a"}, broken: []wire.ID{"1"}}
	world.keep("1", "a")
	world.keep("2", "a")
	cleaner, now := world.cleaner(), time.Now()
	cleaner.Now = func() time.Time { return now }
	for index, step := range []struct {
		later time.Duration
		tried int
	}{{0, 2}, {time.Second, 0}, {time.Minute, 1}, {time.Minute, 0}, {time.Minute, 1}, {3 * time.Minute, 0}} {
		now, world.tried = now.Add(step.later), nil
		if err := cleaner.Round(t.Context()); !errors.Is(err, errStuck) || !world.before.IsZero() {
			t.Errorf("round %d ends with %v, and forgets until %v", index, err, world.before)
		}
		if len(world.tried) != step.tried {
			t.Errorf("round %d has tried %v", index, world.tried)
		}
	}
	world.broken, now = nil, now.Add(time.Minute)
	if err := cleaner.Round(t.Context()); err != nil || world.left("1") != 0 || world.before.IsZero() {
		t.Errorf("left are %d claims, %v", world.left("1"), err)
	}
}
