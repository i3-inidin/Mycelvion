// Tests of the comparison with K09, with answers and a library that the test holds in its hands.

package deletions_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// shop is everything around a comparison.
type shop struct {
	// pages are what the answers cite, page by page.
	pages [][]wire.ID
	// lost are the references that are not in force.
	lost []wire.ID
	// silent is the reference about which K09 does not answer.
	silent wire.ID
	broken error

	asked [][]wire.ID
	noted []deletions.Loss
}

func (s *shop) Cited(_ context.Context, after wire.ID, _ int) (cited []wire.ID, last wire.ID, err error) {
	page := 0
	if after != "" {
		page, err = strconv.Atoi(string(after))
	}
	if err != nil || page == len(s.pages) {
		return nil, "", err
	}
	return s.pages[page], wire.ID(strconv.Itoa(page + 1)), nil
}

func (s *shop) Note(_ context.Context, gone ...deletions.Loss) error {
	s.noted = append(s.noted, gone...)
	return s.broken
}

func (s *shop) Lost(_ context.Context, cited []wire.ID) (lost []deletions.Loss, err error) {
	if slices.Contains(cited, s.silent) {
		return nil, errDown
	}
	s.asked = append(s.asked, cited)
	for _, each := range cited {
		if slices.Contains(s.lost, each) {
			lost = append(lost, deletions.Loss{Source: each, Reason: deletions.StatementEnded})
		}
	}
	return lost, nil
}

func TestEverythingThatIsCitedIsCompared(t *testing.T) {
	many := make([]wire.ID, 1001)
	for index := range many {
		many[index] = wire.NewID()
	}
	last := many[1000]
	shop := &shop{pages: [][]wire.ID{{"a", "b"}, many, {"b", "c"}}, lost: []wire.ID{"a", last, "c"}}
	if err := deletions.NewComparison(shop, shop, time.Hour).Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(shop.asked) != 4 || len(shop.asked[1]) != 1000 || len(shop.asked[2]) != 1 {
		t.Errorf("K09 was asked %d times", len(shop.asked))
	}
	var noted []wire.ID
	for _, each := range shop.noted {
		noted = append(noted, each.Source)
	}
	if !slices.Equal(noted, shop.lost) {
		t.Errorf("noted is %v", noted)
	}
}

func TestAComparisonThatFailsBeginsAgainAtOnce(t *testing.T) {
	shop := &shop{pages: [][]wire.ID{{"a"}, {"b"}, {"c"}}, lost: []wire.ID{"a", "b", "c"}, silent: "b"}
	comparison, noon := deletions.NewComparison(shop, shop, time.Hour), time.Now()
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
