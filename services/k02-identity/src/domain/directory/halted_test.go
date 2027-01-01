// Tests of what an IDM can still do while the key of the names is halted in K14 (K02 LLD 8).

package directory_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory/directorytest"
)

// bothWays returns a directory twice: with the key of the names, and while this key is halted.
func bothWays(t *testing.T, rule directory.Rule) (open, halted *directory.Directory, people *directorytest.People) {
	t.Helper()
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people, rule.Allowed = directorytest.NewPeople(), []string{"g-staff"}
	rules := directory.Rules{issuer: rule}
	return directory.New(people, directorytest.Vault{}, areas, rules),
		directory.New(people, directorytest.Vault{Failure: directory.ErrNamesHalted}, areas, rules), people
}

// saying returns a push that says only whether somebody may use the platform.
func saying(active bool) func(directory.Profile) (directory.Profile, error) {
	return func(before directory.Profile) (directory.Profile, error) {
		before.Active = &active
		return before, nil
	}
}

func TestASuspensionDoesNotWaitForTheNames(t *testing.T) {
	subject := ada("", true).Subject
	pushed := profile("ada")
	pushed.Active = new(false)
	push := map[string]func(own *directory.Directory) error{
		"a change": func(own *directory.Directory) error {
			_, err := own.Revise(t.Context(), subject, saying(false))
			return err
		},
		"a new account": func(own *directory.Directory) error {
			_, err := own.Enrol(t.Context(), subject, pushed)
			return err
		},
	}
	for name, brought := range map[string]directory.Source{
		"a change": directory.SCIM, "a new account": directory.SignIn,
	} {
		open, halted, people := bothWays(t, directory.Rule{Pushed: true})
		before := observe(t, open, ada(brought, true, "g-staff"))
		for range 2 { // the IDM pushes again, because it got an error
			if err := push[name](halted); !errors.Is(err, directory.ErrNamesHalted) {
				t.Errorf("%s: %v", name, err)
			}
		}
		found := people.All[subject]
		if found.State != directory.Suspended || found.Source != brought || found.Names != before.Names {
			t.Errorf("%s: %+v", name, found)
		}
		once := []directory.Kind{directory.PersonProvisioned, directory.PersonSuspended}
		if !slices.Equal(people.Kinds, once) {
			t.Errorf("%s: changes %v", name, people.Kinds)
		}
		if err := push[name](open); err != nil || people.All[subject].Source != directory.SCIM {
			t.Errorf("%s, after the halt: %+v, %v", name, people.All[subject], err)
		}
		if back, err := open.Revise(t.Context(), subject, saying(true)); err != nil || back.State != directory.Active {
			t.Errorf("%s, pushed back: %+v, %v", name, back, err)
		}
	}
}

func TestAListingDoesNotTakeBackAPushedSuspension(t *testing.T) {
	for _, brought := range []directory.Source{directory.SignIn, directory.Reconcile} {
		open, halted, people := bothWays(t, directory.Rule{Pushed: true, Listed: true})
		subject := observe(t, open, ada(brought, true, "g-staff")).Subject
		if _, err := halted.Revise(t.Context(), subject, saying(false)); !errors.Is(err, directory.ErrNamesHalted) {
			t.Errorf("%s: %v", brought, err)
		}
		// The IDM still lists the person as active, during the halt and after it.
		for _, own := range []*directory.Directory{halted, open} {
			listing := directory.Listing{Began: time.Now()}
			if _, err := own.Follow(t.Context(), ada("", true, "g-staff"), listing); err != nil {
				t.Errorf("%s: %v", brought, err)
			}
			if found := people.All[subject]; found.State != directory.Suspended || len(found.Groups) != 1 {
				t.Errorf("%s: after the listing %+v", brought, found)
			}
		}
	}
}

func TestWhatGivesWaitsForTheNames(t *testing.T) {
	open, halted, people := bothWays(t, directory.Rule{Pushed: true})
	subject := observe(t, open, ada(directory.SCIM, false)).Subject
	enrol(t, open, grace, profile("grace"))
	version := people.All[grace].Version
	for name, push := range map[string]func() error{
		"back again":   func() error { _, err := halted.Revise(t.Context(), subject, saying(true)); return err },
		"still active": func() error { _, err := halted.Revise(t.Context(), grace, saying(true)); return err },
		"new": func() error {
			_, err := halted.Enrol(t.Context(), directory.Subject{Issuer: issuer, ID: "0c33"}, profile("new"))
			return err
		},
	} {
		if err := push(); !errors.Is(err, directory.ErrNamesHalted) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(people.All) != 2 || people.All[subject].State != directory.Suspended ||
		people.All[grace].Version != version {
		t.Errorf("people %+v", people.All)
	}
	refusal := errors.New("no such attribute")
	_, err := halted.Revise(t.Context(), grace, func(directory.Profile) (directory.Profile, error) {
		return directory.Profile{}, refusal
	})
	if !errors.Is(err, refusal) || people.All[grace].State != directory.Active {
		t.Errorf("a push that cannot be used: %v", err)
	}
	if _, err := halted.Remove(t.Context(), grace, directory.SCIM); err != nil || !gone(people, grace) {
		t.Errorf("a deletion: %v, %+v", err, people.All[grace])
	}
}

// gone reports whether somebody has left.
func gone(people *directorytest.People, subject directory.Subject) bool {
	person := people.All[subject]
	return person.Left()
}

func TestAKnownPersonSignsInWithoutTheKeyOfTheNames(t *testing.T) {
	for name, test := range map[string]struct {
		// known says whether the person was here before, and suspended whether an IDM has suspended them.
		known, suspended bool
		groups           []string
		refused          error
		unnamed          bool
	}{
		"known":                    {true, false, []string{"g-staff", "g-new"}, nil, true},
		"in no allowed group now":  {true, false, []string{"g-new"}, directory.ErrNotAllowed, true},
		"suspended":                {true, true, []string{"g-staff"}, directory.ErrInactive, false},
		"new":                      {false, false, []string{"g-staff"}, directory.ErrNamesHalted, false},
		"new, in no allowed group": {false, false, []string{"g-new"}, directory.ErrNotAllowed, false},
	} {
		open, halted, people := bothWays(t, directory.Rule{})
		if test.known {
			observe(t, open, ada(directory.SignIn, true, "g-staff"))
		}
		if test.suspended {
			observe(t, open, ada(directory.Reconcile, false, "g-staff"))
		}
		subject := ada("", true).Subject
		before := people.All[subject]
		seen := ada("", false, test.groups...)
		seen.Names.Display = "Somebody else"
		person, unnamed, err := halted.SignIn(t.Context(), seen)
		if !errors.Is(err, test.refused) || unnamed != test.unnamed || (person != nil) != test.known {
			t.Errorf("%s: %+v, %v, %v", name, person, unnamed, err)
		}
		after := people.All[subject]
		if _, here := people.All[subject]; here != test.known || after.Names != before.Names {
			t.Errorf("%s: afterwards %+v", name, after)
		}
		if test.unnamed && len(after.Groups) != len(test.groups) {
			t.Errorf("%s: the groups are %v", name, after.Groups)
		}
	}
}

func TestAListingCountsWithoutTheNames(t *testing.T) {
	open, halted, people := bothWays(t, directory.Rule{Listed: true})
	first := observe(t, open, ada(directory.SignIn, true, "g-staff", "g-old"))
	renamed := ada("", true, "g-staff")
	renamed.Names.Display = "Somebody else"
	listed := func(seen directory.Observation) (bool, error) {
		return halted.Follow(t.Context(), seen, directory.Listing{Began: time.Now()})
	}
	for _, expected := range []bool{true, false} {
		if changed, err := listed(renamed); changed != expected || !errors.Is(err, directory.ErrNamesHalted) {
			t.Errorf("changed %v, %v", changed, err)
		}
	}
	found := people.All[first.Subject]
	if !slices.Equal(found.Groups, []string{"g-staff"}) || found.Names != first.Names ||
		found.Source != directory.Reconcile {
		t.Errorf("a group fewer: %+v", found)
	}
	if changed, err := listed(ada("", true, "g-other")); !changed || !errors.Is(err, directory.ErrNamesHalted) {
		t.Errorf("in no allowed group: %v, %v", changed, err)
	}
	if found = people.All[first.Subject]; found.State != directory.Suspended {
		t.Errorf("in no allowed group: %s", found.State)
	}
	stranger := ada("", true, "g-staff")
	stranger.Subject = grace
	if changed, err := listed(stranger); changed || !errors.Is(err, directory.ErrNamesHalted) || len(people.All) != 1 {
		t.Errorf("somebody new: %v, %v, %d people", changed, err, len(people.All))
	}
	if !follow(t, open, renamed) || people.All[first.Subject].Names == first.Names {
		t.Error("after the halt the names are still the old ones")
	}
}
