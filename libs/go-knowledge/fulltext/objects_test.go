// Test of what the index says it holds.

package fulltext_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestTheIndexNamesEverythingItHolds(t *testing.T) {
	index, in, ctx := open(t), partition(t), servicetest.Run(t)
	var expected []wire.ID
	for range 3 {
		made := entries(t, english, identifier)
		put(t, index, in, made)
		expected = append(expected, made[0].Passage.Object)
		// What no search finds any more is there all the same.
		if err := index.Retire(ctx, in, []wire.ID{made[0].Passage.ID, made[1].Passage.ID}); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(expected)
	first, next, err := index.Objects(ctx, in, "", 2)
	if err != nil || !slices.Equal(first, expected[:2]) || next != expected[1] {
		t.Fatalf("the first are %v, then %q, %v", first, next, err)
	}
	last, next, err := index.Objects(ctx, in, next, 2)
	if err != nil || !slices.Equal(last, expected[2:]) || next != "" {
		t.Errorf("the last are %v, then %q, %v", last, next, err)
	}
	if none, next, err := index.Objects(ctx, partition(t), "", 2); err != nil || len(none) > 0 || next != "" {
		t.Errorf("an index that is not there holds %v, then %q, %v", none, next, err)
	}
}
