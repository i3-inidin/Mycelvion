// Tests of what a listing of the IDM changes (K02 LLD 6.3).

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

// follower returns a directory that follows the listing of an IDM, which can push its people as well.
func follower(t *testing.T, pushed bool) (*directory.Directory, *directorytest.People) {
	t.Helper()
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people := directorytest.NewPeople()
	rules := directory.Rules{issuer: {Allowed: []string{"g-staff"}, Pushed: pushed, Listed: true}}
	return directory.New(people, directorytest.Vault{}, areas, rules), people
}

// follow lets a listing that was read just now say something about a person.
func follow(t *testing.T, own *directory.Directory, seen directory.Observation, held ...string) bool {
	t.Helper()
	listing := directory.Listing{Began: time.Now(), Held: map[string]bool{}}
	for _, group := range held {
		listing.Held[group] = true
	}
	changed, err := own.Follow(t.Context(), seen, listing)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func TestWhoComesInWithAListing(t *testing.T) {
	for name, test := range map[string]struct {
		seen  directory.Observation
		comes bool
	}{
		"in an allowed group":               {ada("", true, "g-other", "g-staff"), true},
		"in no allowed group":               {ada("", true, "g-other"), false},
		"disabled, but in an allowed group": {ada("", false, "g-staff"), false},
	} {
		own, people := follower(t, false)
		if changed := follow(t, own, test.seen); changed != test.comes || (len(people.All) == 1) != test.comes {
			t.Errorf("%s: changed %v, %d people", name, changed, len(people.All))
		}
		if again := follow(t, own, test.seen); again {
			t.Errorf("%s: the same listing changes something again", name)
		}
		if person := people.All[test.seen.Subject]; test.comes &&
			(person.State != directory.Active || person.Source != directory.Reconcile || len(person.Groups) != 2) {
			t.Errorf("%s: %+v", name, person)
		}
	}
}

func TestAListingCorrectsWhatIsKnown(t *testing.T) {
	scim, signIn, reconcile := directory.SCIM, directory.SignIn, directory.Reconcile
	member, suspended := ada(signIn, true, "g-staff", "a"), ada(scim, false, "g-staff")
	for name, test := range map[string]struct {
		// pushed says that the IDM pushes its people; before is what K02 has heard, and gone that the
		// person has left since.
		pushed bool
		before directory.Observation
		gone   bool
		seen   directory.Observation
		state  directory.State
		source directory.Source
		groups []string
	}{
		"other groups": {before: member, seen: ada("", true, "g-staff", "b"),
			state: directory.Active, source: reconcile, groups: []string{"b", "g-staff"}},
		"in no allowed group any more": {before: member, seen: ada("", true, "a"),
			state: directory.Suspended, source: reconcile, groups: []string{"a"}},
		"disabled": {before: member, seen: ada("", false, "g-staff", "a"),
			state: directory.Suspended, source: reconcile, groups: []string{"a", "g-staff"}},
		"enabled again": {before: ada(reconcile, false, "g-staff"), seen: ada("", true, "g-staff"),
			state: directory.Active, source: reconcile, groups: []string{"g-staff"}},
		"back after leaving": {before: member, gone: true, seen: ada("", true, "g-staff"),
			state: directory.Active, source: reconcile, groups: []string{"g-staff"}},
		"back, but in no allowed group": {before: member, gone: true, seen: ada("", true, "a"),
			state: directory.Deprovisioned, source: signIn},
		"not pushed any more": {before: suspended, seen: ada("", true, "g-staff"),
			state: directory.Active, source: reconcile, groups: []string{"g-staff"}},

		"pushed, other groups": {pushed: true, before: ada(scim, true, "a"), seen: ada("", true, "b"),
			state: directory.Active, source: scim, groups: []string{"b"}},
		"pushed, disabled": {pushed: true, before: ada(scim, true), seen: ada("", false),
			state: directory.Suspended, source: scim},
		"pushed as disabled, active in the listing": {pushed: true, before: suspended, seen: ada("", true, "g-staff"),
			state: directory.Suspended, source: scim, groups: []string{"g-staff"}},
		"pushed as gone, still in the listing": {pushed: true, before: ada(scim, true), gone: true,
			seen: ada("", true, "g-staff"), state: directory.Deprovisioned, source: scim},
	} {
		own, people := follower(t, test.pushed)
		first := observe(t, own, test.before)
		if test.gone {
			if _, err := own.Remove(t.Context(), first.Subject, directory.SCIM); err != nil {
				t.Fatal(err)
			}
		}
		follow(t, own, test.seen)
		person := people.All[first.Subject]
		if person.Pseudonym != first.Pseudonym || person.State != test.state || person.Source != test.source ||
			!slices.Equal(person.Groups, test.groups) {
			t.Errorf("%s: %+v", name, person)
		}
		if again := follow(t, own, test.seen); again {
			t.Errorf("%s: the same listing changes something again", name)
		}
	}
}

func TestAListingTellsTheNamesOfWhomItKeeps(t *testing.T) {
	for pushed, expected := range map[bool]string{false: "Ada L.", true: "Ada"} {
		own, people := follower(t, pushed)
		first := observe(t, own, ada(directory.SCIM, true, "g-staff"))
		renamed := ada("", true, "g-staff")
		renamed.Names.Display = "Ada L."
		follow(t, own, renamed)
		person := people.All[first.Subject]
		if names, err := own.Names(t.Context(), &person); err != nil || names.Display != expected {
			t.Errorf("pushed %v: called %+v, %v", pushed, names, err)
		}
	}
}

func TestAnOlderListingChangesNobody(t *testing.T) {
	own, people := follower(t, true)
	before := directory.Listing{Began: time.Now()}
	first := observe(t, own, ada(directory.SCIM, true, "a"))
	// The push came after the listing was read, so the listing cannot know better.
	if changed, err := own.Follow(t.Context(), ada("", false), before); err != nil || changed {
		t.Errorf("changed %v, %v", changed, err)
	}
	if person := people.All[first.Subject]; person.State != directory.Active || len(person.Groups) != 1 {
		t.Errorf("after the listing %+v", person)
	}
	if !follow(t, own, ada("", false)) {
		t.Error("the next listing changes nothing either")
	}
}

func TestTheMembersOfAHeldGroupStayInIt(t *testing.T) {
	own, people := follower(t, false)
	subject := observe(t, own, ada(directory.SignIn, true, "g-staff", "a")).Subject
	follow(t, own, ada("", true, "b"), "g-staff", "g-other")
	if person := people.All[subject]; person.State != directory.Active ||
		!slices.Equal(person.Groups, []string{"b", "g-staff"}) {
		t.Errorf("while the group is held: %+v", person)
	}
	follow(t, own, ada("", true, "b"))
	if person := people.All[subject]; person.State != directory.Suspended || len(person.Groups) != 1 {
		t.Errorf("afterwards: %+v", person)
	}
}

func TestASignInSaysNothingThatAListingTells(t *testing.T) {
	own, people := follower(t, false)
	follow(t, own, ada("", true, "g-staff"))
	subject := ada("", true).Subject
	version := people.All[subject].Version
	person, _, err := own.SignIn(t.Context(), ada("", true, "a"))
	if err != nil || person.Version != version || person.Source != directory.Reconcile {
		t.Errorf("after a sign-in %+v, %v", person, err)
	}
	// Without the listing the sign-ins have to tell it again.
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := directory.Rules{issuer: {Allowed: []string{"g-staff"}}}
	own = directory.New(people, directorytest.Vault{}, areas, rules)
	person, _, err = own.SignIn(t.Context(), ada("", true, "g-staff", "a"))
	if err != nil || person.Source != directory.SignIn || len(person.Groups) != 2 {
		t.Errorf("without the listing %+v, %v", person, err)
	}
}

func TestWhoIsGoneIsDismissedOnce(t *testing.T) {
	own, people := follower(t, true)
	subject := observe(t, own, ada(directory.SCIM, true, "a")).Subject
	for _, expected := range []bool{true, false} {
		if changed, err := own.Dismiss(t.Context(), subject); err != nil || changed != expected {
			t.Errorf("changed %v, %v", changed, err)
		}
	}
	if person := people.All[subject]; person.State != directory.Deprovisioned || len(person.Groups) != 0 {
		t.Errorf("after leaving %+v", person)
	}
	if changed, err := own.Dismiss(t.Context(), grace); err != nil || changed {
		t.Errorf("somebody unknown: changed %v, %v", changed, err)
	}
}

func TestTheGroupsThatTheConfigurationNames(t *testing.T) {
	areas, err := directory.NewAreas([]wire.Area{"trade", "works"}, []directory.AreaOfGroup{
		{Issuer: issuer, Group: "g-works", Area: "works"}, {Issuer: issuer, Group: "g-staff", Area: "trade"},
		{Issuer: issuer + "/2", Group: "g-other", Area: "trade"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rules := directory.Rules{issuer: {
		Allowed: []string{"g-staff", "g-guests"}, Entitled: []string{"g-admins", "g-works"},
	}}
	own := directory.New(directorytest.NewPeople(), directorytest.Vault{}, areas, rules)
	if found := own.Mapped(issuer); !slices.Equal(found, []string{"g-admins", "g-guests", "g-staff", "g-works"}) {
		t.Errorf("groups %v", found)
	}
}

func TestAPushTakesOverOnlyTheSuspensionThatItNames(t *testing.T) {
	renamed := func(before directory.Profile) (directory.Profile, error) {
		before.Names.Display = "Ada L."
		return before, nil
	}
	for name, test := range map[string]struct {
		push   func(directory.Profile) (directory.Profile, error)
		source directory.Source
		// called is the name after the push, and back the state after the return into the allowed group.
		called string
		back   directory.State
	}{
		"a new name":   {renamed, directory.Reconcile, "Ada L.", directory.Active},
		"a suspension": {saying(false), directory.SCIM, "Ada", directory.Suspended},
	} {
		open, halted, people := bothWays(t, directory.Rule{Pushed: true, Listed: true})
		subject := observe(t, open, ada(directory.SignIn, true, "g-staff")).Subject
		follow(t, open, ada("", true, "g-other"))
		if _, err := halted.Revise(t.Context(), subject, renamed); !errors.Is(err, directory.ErrNamesHalted) ||
			people.All[subject].Source != directory.Reconcile {
			t.Errorf("%s, while the key is halted: %+v, %v", name, people.All[subject], err)
		}
		person, err := open.Revise(t.Context(), subject, test.push)
		if err != nil || person.State != directory.Suspended || person.Source != test.source {
			t.Fatalf("%s: %+v, %v", name, person, err)
		}
		if names, err := open.Names(t.Context(), person); err != nil || names.Display != test.called {
			t.Errorf("%s: called %+v, %v", name, names, err)
		}
		follow(t, open, ada("", true, "g-staff"))
		if found := people.All[subject]; found.State != test.back {
			t.Errorf("%s, back in the group: %+v", name, found)
		}
	}
}
