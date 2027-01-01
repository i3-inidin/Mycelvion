// Tests of who may use the platform after a sign-in at the IDM (K02 LLD 6.2).

package directory_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory/directorytest"
)

func TestWhoMaySignIn(t *testing.T) {
	active, suspended := ada(directory.SCIM, true), ada(directory.SCIM, false)
	member := ada(directory.SignIn, true, "g-staff")
	for name, test := range map[string]struct {
		// before is what the directory has heard about the person already, groups what the IDM says now.
		before  []directory.Observation
		groups  []string
		refused error
		// known says whether the directory knows the person afterwards.
		known bool
	}{
		"new, in an allowed group": {nil, []string{"g-other", "g-staff"}, nil, true},
		"new, in no allowed group": {nil, []string{"g-other"}, directory.ErrNotAllowed, false},
		"new, in no group":         {nil, nil, directory.ErrNotAllowed, false},
		"left the allowed group":   {[]directory.Observation{member}, nil, directory.ErrNotAllowed, true},
		"known from SCIM":          {[]directory.Observation{active}, nil, nil, true},
		"suspended": {[]directory.Observation{active, suspended}, []string{"g-staff"},
			directory.ErrInactive, true},
		"suspended and back again": {[]directory.Observation{suspended, active}, nil, nil, true},
	} {
		own, people := start(t)
		for _, seen := range test.before {
			observe(t, own, seen)
		}
		seen := ada("", false, test.groups...)
		person, _, err := own.SignIn(t.Context(), seen)
		if !errors.Is(err, test.refused) || (person != nil) != test.known || (len(people.All) == 1) != test.known {
			t.Errorf("%s: %+v, %v, %d people", name, person, err, len(people.All))
		}
	}
}

func TestSomebodyWithoutAnAreaCannotSignIn(t *testing.T) {
	works := directory.AreaOfGroup{Issuer: issuer, Group: "g-works", Area: "works"}
	areas, err := directory.NewAreas([]wire.Area{"trade", "works"}, []directory.AreaOfGroup{works})
	if err != nil {
		t.Fatal(err)
	}
	people, rules := directorytest.NewPeople(), directory.Rules{issuer: {Allowed: []string{"g-staff"}}}
	own := directory.New(people, directorytest.Vault{}, areas, rules)
	if person, _, err := own.SignIn(t.Context(), ada("", false, "g-staff")); !errors.Is(err, directory.ErrNoArea) ||
		person != nil || len(people.All) != 0 {
		t.Errorf("new without an area: %+v, %v", person, err)
	}
	person, _, err := own.SignIn(t.Context(), ada("", false, "g-staff", "g-works"))
	if err != nil || len(person.Areas) != 1 || person.Areas[0] != "works" {
		t.Errorf("with an area: %+v, %v", person, err)
	}
	// The groups at the IDM have changed since.
	person, _, err = own.SignIn(t.Context(), ada("", false, "g-staff"))
	if !errors.Is(err, directory.ErrNoArea) || person == nil || len(person.Areas) != 0 {
		t.Errorf("without an area any more: %+v, %v", person, err)
	}
}
