// Tests of the comparison with K09.

package deletions_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

func TestEverythingThatIsCitedIsCompared(t *testing.T) {
	many := make([]wire.ID, 1001)
	for index := range many {
		many[index] = wire.NewID()
	}
	slices.Sort(many)
	last := many[1000]
	shop := &shop{lost: []wire.ID{"a", last, "c"}, kept: [][]deletions.Quoting{
		{answer("1", "b", "a"), answer("2", "b")}, {answer("3", many...)}, {answer("4", "b", "c")},
	}}
	if err := shop.comparison().Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(shop.asked) != 4 || len(shop.asked[0]) != 2 || len(shop.asked[1]) != 1000 || len(shop.asked[2]) != 1 {
		t.Errorf("K09 was asked %d times", len(shop.asked))
	}
	if !slices.Equal(shop.noted, shop.lost) || len(shop.entries) != 0 {
		t.Errorf("noted is %v, held back %v", shop.noted, shop.entries)
	}
}

func TestAComparisonThatFailsBeginsAgainAtOnce(t *testing.T) {
	shop := &shop{lost: []wire.ID{"a", "b", "c"}, silent: "b", kept: [][]deletions.Quoting{
		{answer("1", "a")}, {answer("2", "b")}, {answer("3", "c")},
	}}
	comparison, noon := deletions.NewComparison(shop, shop, shop, passing, time.Hour), time.Now()
	comparison.Now = func() time.Time { return noon }
	round := func(asked int, fails error) {
		t.Helper()
		if err := comparison.Round(t.Context()); !errors.Is(err, fails) || !errors.Is(comparison.Fault(), fails) {
			t.Errorf("the round ends with %v, and the notice is %v", err, comparison.Fault())
		}
		if len(shop.asked) != asked {
			t.Errorf("K09 has answered %d times, not %d", len(shop.asked), asked)
		}
	}
	round(1, errDown)
	shop.silent = ""
	round(4, nil)
	// It is not time for the next one, so nobody asks.
	shop.silent = "a"
	round(4, nil)
	noon = noon.Add(time.Hour)
	round(4, errDown)
	shop.silent, shop.broken = "", errDown
	round(5, errDown)
	shop.broken = nil
	round(8, nil)
	round(8, nil)
	comparison.Hurry()
	round(11, nil)
	round(11, nil)
}

func TestWhatK09DoesNotKnowIsHeldBackUntilItSaysMore(t *testing.T) {
	shop := &shop{kept: one(answer("1", "a", "b", "c"), answer("2", "x"))}
	comparison := shop.comparison()
	for _, step := range []struct {
		name          string
		lost, unknown []wire.ID
		entries       []string
		withheld      []wire.ID
	}{
		{"all in force", nil, nil, nil, nil},
		{"two unknown", nil, []wire.ID{"a", "b"}, []string{"talk withheld [a b] 2"}, []wire.ID{"a", "b"}},
		{"nothing new", nil, []wire.ID{"a", "b"}, nil, []wire.ID{"a", "b"}},
		{
			"one back, another one unknown", nil, []wire.ID{"b", "c"},
			[]string{"talk withheld [c] 1", "talk given back [a] 1"}, []wire.ID{"b", "c"},
		},
		// What is gone is not given out again before it is taken out.
		{"one gone", []wire.ID{"b"}, []wire.ID{"c"}, nil, []wire.ID{"b", "c"}},
		{"all in force again", nil, nil, []string{"talk given back [b c] 2"}, nil},
	} {
		shop.lost, shop.unknown, shop.entries, shop.noted = step.lost, step.unknown, nil, nil
		if err := comparison.Round(t.Context()); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := shop.kept[0][0].Withheld; !slices.Equal(got, step.withheld) {
			t.Errorf("%s: held back is %v", step.name, got)
		}
		if !slices.Equal(shop.entries, step.entries) || !slices.Equal(shop.noted, step.lost) {
			t.Errorf("%s: the chain has %q, noted is %v", step.name, shop.entries, shop.noted)
		}
		if missing := comparison.Missing(); (missing == nil) != (len(step.withheld) == 0) {
			t.Errorf("%s: the notice is %v", step.name, missing)
		}
	}
}

func TestNothingIsHeldBackOrGivenBackWithoutItsProof(t *testing.T) {
	before := answer("1", "a", "b")
	before.Withheld = []wire.ID{"a"}
	shop := &shop{kept: one(before), chain: errDown}
	for _, unknown := range [][]wire.ID{nil, {"a", "b"}} {
		shop.unknown = unknown
		if err := shop.comparison().Round(t.Context()); !errors.Is(err, errDown) {
			t.Errorf("the round ends with %v", err)
		}
		if got := shop.kept[0][0].Withheld; !slices.Equal(got, before.Withheld) {
			t.Errorf("held back is %v", got)
		}
	}
}

// Another instance has done a part of it, and the answer has lost a source, after this one has read the list.
func TestWhatIsDoneIsDecidedWithTheAnswerAsItIs(t *testing.T) {
	shop := &shop{kept: one(answer("1", "a", "b", "c")), unknown: []wire.ID{"a", "b", "c"}}
	shop.faster = func() {
		shop.kept[0][0].Sources = []wire.ID{"a", "b"}
		shop.kept[0][0].Withheld = []wire.ID{"a", "c"}
	}
	if err := shop.comparison().Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"talk withheld [b] 1"}; !slices.Equal(shop.entries, want) {
		t.Errorf("the chain has %q", shop.entries)
	}
	if got := shop.kept[0][0].Withheld; !slices.Equal(got, []wire.ID{"a", "b"}) {
		t.Errorf("held back is %v", got)
	}
}

func TestOnlyStuckAnswersAreTriedAgain(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, stuck: []wire.ID{"1", "2", "3", "4", "5"}, kept: [][]deletions.Quoting{
		{answer("1", "a"), answer("2", "a"), answer("3", "a"), answer("4", "a"), answer("5", "a")},
		{answer("6", "a"), answer("7", "b")},
	}}
	comparison, now := deletions.NewComparison(shop, shop, shop, passing, 5*time.Minute), time.Now()
	comparison.Now = func() time.Time { return now }
	round := func(later time.Duration, fails error, tried ...wire.ID) {
		t.Helper()
		now, shop.tried = now.Add(later), nil
		if err := comparison.Round(t.Context()); !errors.Is(err, fails) || !errors.Is(comparison.Fault(), fails) {
			t.Errorf("the round ends with %v, and the notice is %v", err, comparison.Fault())
		}
		if !slices.Equal(shop.tried, tried) {
			t.Errorf("tried are %v, not %v", shop.tried, tried)
		}
	}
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

func TestAComparisonBreaksOffWhenNothingWorks(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, kept: one(answer("1", "a"), answer("2", "a")), chain: errDown}
	if err := shop.comparison().Round(t.Context()); !errors.Is(err, errDown) || len(shop.tried) != 1 {
		t.Errorf("tried are %v, %v", shop.tried, err)
	}
}
