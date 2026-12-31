// Tests of the comparison with K09, with answers and a library that the test holds in its hands.

package deletions_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// shop is everything around a comparison.
type shop struct {
	// kept are the answers, which are listed in parts. Each source has a claim of its own.
	kept [][]deletions.Quoting
	// lost and unknown are the references that are not in force.
	lost, unknown []wire.ID
	// silent is the reference about which K09 does not answer.
	silent wire.ID
	broken error
	// stuck are answers that cannot be changed.
	stuck []wire.ID
	chain error

	asked   [][]wire.ID
	noted   []wire.ID
	entries []string
}

func (s *shop) Cited(_ context.Context, after wire.ID, _ int) ([]deletions.Quoting, error) {
	for index, part := range s.kept {
		if after == "" {
			return part, nil
		}
		if part[len(part)-1].Answer == after && index+1 < len(s.kept) {
			return s.kept[index+1], nil
		}
	}
	return nil, nil
}

func (s *shop) Note(_ context.Context, gone ...deletions.Loss) error {
	for _, each := range gone {
		s.noted = append(s.noted, each.Source)
	}
	return s.broken
}

func (s *shop) Withhold(
	_ context.Context, which deletions.Quoting, sources []wire.ID, prove func(answers.Answer) error,
) error {
	if slices.Contains(s.stuck, which.Answer) {
		return errDown
	}
	var whole answers.Answer
	for _, each := range which.Sources {
		whole.Claims = append(whole.Claims, answers.Claim{Citations: []answers.Citation{{Original: each}}})
	}
	if err := prove(whole); err != nil {
		return err
	}
	s.each(func(kept *deletions.Quoting) {
		if kept.Answer == which.Answer {
			kept.Withheld = sources
		}
	})
	return nil
}

func (s *shop) Withheld(context.Context) (deletions.Withheld, error) {
	var found deletions.Withheld
	s.each(func(kept *deletions.Quoting) {
		if len(kept.Withheld) > 0 {
			found.Answers++
			found.Sources += len(kept.Withheld)
		}
	})
	return found, s.broken
}

// each goes through all answers.
func (s *shop) each(take func(kept *deletions.Quoting)) {
	for _, part := range s.kept {
		for index := range part {
			take(&part[index])
		}
	}
}

func (s *shop) Standing(_ context.Context, cited []wire.ID) (found deletions.Standing, err error) {
	if slices.Contains(cited, s.silent) {
		return found, errDown
	}
	s.asked = append(s.asked, cited)
	for _, each := range cited {
		if slices.Contains(s.lost, each) {
			found.Lost = append(found.Lost, deletions.Loss{Source: each, Reason: deletions.StatementEnded})
		}
		if slices.Contains(s.unknown, each) {
			found.Unknown = append(found.Unknown, each)
		}
	}
	return found, nil
}

func (s *shop) ClaimsWithheld(_ context.Context, conversation wire.ID, sources []wire.ID, claims int) error {
	return s.write("withheld", conversation, sources, claims)
}

func (s *shop) ClaimsGivenBack(_ context.Context, conversation wire.ID, sources []wire.ID, claims int) error {
	return s.write("given back", conversation, sources, claims)
}

// write adds an entry to the chain.
func (s *shop) write(change string, conversation wire.ID, sources []wire.ID, claims int) error {
	if s.chain == nil {
		s.entries = append(s.entries, fmt.Sprintf("%s %s %v %d", conversation, change, sources, claims))
	}
	return s.chain
}

// comparison returns one that is always due.
func (s *shop) comparison() *deletions.Comparison { return deletions.NewComparison(s, s, s, 0) }

// answer returns a kept answer.
func answer(id wire.ID, sources ...wire.ID) deletions.Quoting {
	return deletions.Quoting{Conversation: "talk", Answer: id, Sources: sources}
}

// one returns answers that are listed in one part.
func one(kept ...deletions.Quoting) [][]deletions.Quoting { return [][]deletions.Quoting{kept} }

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
	comparison, noon := deletions.NewComparison(shop, shop, shop, time.Hour), time.Now()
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

func TestAStuckAnswerDoesNotHoldUpTheComparison(t *testing.T) {
	shop := &shop{unknown: []wire.ID{"a"}, stuck: []wire.ID{"1"}, kept: one(
		answer("1", "a"), answer("2", "a"), answer("3", "a"), answer("4", "a"), answer("5", "a"),
	)}
	if err := shop.comparison().Round(t.Context()); !errors.Is(err, errDown) || len(shop.entries) != 4 {
		t.Errorf("held back are %v, %v", shop.entries, err)
	}
	shop.unknown, shop.entries, shop.stuck = nil, nil, []wire.ID{"2", "3", "4", "5"}
	shop.each(func(kept *deletions.Quoting) { kept.Withheld = []wire.ID{"a"} })
	shop.kept = append(shop.kept, []deletions.Quoting{{Answer: "6", Sources: []wire.ID{"a"}, Withheld: []wire.ID{"a"}}})
	if err := shop.comparison().Round(t.Context()); err == nil || len(shop.entries) != 1 {
		t.Errorf("after many failures the comparison goes on: %v, %v", shop.entries, err)
	}
}
