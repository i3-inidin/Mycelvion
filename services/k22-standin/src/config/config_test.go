// Tests of the list of components.

package config

import (
	"slices"
	"testing"
)

func TestPlacesFollowFromTheList(t *testing.T) {
	got, err := places(" k13, k14:3,,k09-search")
	want := []Place{{"k13", "k13"}, {"k14-1", "k14"}, {"k14-2", "k14"}, {"k14-3", "k14"}, {"k09-search", "k09-search"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, wrong := range []string{"k14:", "k14:0", "k14:10", "k14:many"} {
		if _, err := places(wrong); err == nil {
			t.Errorf("%q is accepted", wrong)
		}
	}
}
