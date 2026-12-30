// Tests of the areas of people (K02 LLD 3.3).

package directory_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

func TestTheAreasOfAPerson(t *testing.T) {
	works := directory.AreaOfGroup{Issuer: issuer, Group: "g-works", Area: "works"}
	trade := directory.AreaOfGroup{Issuer: issuer, Group: "g-trade", Area: "trade"}
	elsewhere := directory.AreaOfGroup{Issuer: issuer + "/2", Group: "g-staff", Area: "trade"}
	several, err := directory.NewAreas([]wire.Area{"works", "trade"}, []directory.AreaOfGroup{works, trade, elsewhere})
	if err != nil {
		t.Fatal(err)
	}
	one, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		areas    directory.Areas
		groups   []string
		expected []wire.Area
	}{
		"one area, no group":          {one, nil, []wire.Area{"default"}},
		"group of one area":           {several, []string{"other", "g-works"}, []wire.Area{"works"}},
		"groups of both areas":        {several, []string{"g-works", "g-trade"}, []wire.Area{"trade", "works"}},
		"no group of an area":         {several, []string{"other"}, []wire.Area{}},
		"group of another IDM's area": {several, []string{"g-staff"}, []wire.Area{}},
	} {
		if found := test.areas.Of(issuer, test.groups); !slices.Equal(found, test.expected) {
			t.Errorf("%s: %v", name, found)
		}
	}
	for name, groups := range map[string][]directory.AreaOfGroup{
		"unknown area":      {{Issuer: issuer, Group: "g", Area: "nowhere"}},
		"group leads twice": {works, {Issuer: issuer, Group: "g-works", Area: "trade"}},
	} {
		if _, err := directory.NewAreas([]wire.Area{"works", "trade"}, groups); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := directory.NewAreas(nil, nil); err == nil {
		t.Error("an installation without an area was accepted")
	}
}
