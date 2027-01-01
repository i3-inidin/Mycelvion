// Tests of what an IDM pushes about its people (K02 LLD 6.1).

package directory_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory/directorytest"
)

// grace is another person than ada at the same IDM.
var grace = directory.Subject{Issuer: issuer, ID: "4b2a"}

// profile returns what an IDM pushes about somebody with a user name.
func profile(user string) directory.Profile {
	return directory.Profile{Active: new(true), Names: directory.Names{Display: "Ada", User: user}}
}

// enrol fails the test when a person is refused.
func enrol(
	t *testing.T, own *directory.Directory, subject directory.Subject, pushed directory.Profile,
) directory.Person {
	t.Helper()
	person, err := own.Enrol(t.Context(), subject, pushed)
	if err != nil {
		t.Fatal(err)
	}
	return *person
}

func TestSomebodyIsPushedIntoTheDirectory(t *testing.T) {
	member, subject := ada(directory.SignIn, true, "a"), ada("", true).Subject
	added, changed := directory.PersonProvisioned, directory.PersonChanged
	for name, test := range map[string]struct {
		// before happens ahead of the push.
		before func(own *directory.Directory)
		pushed bool
		kinds  []directory.Kind
		groups int
		same   bool
	}{
		"new": {nil, true, []directory.Kind{added}, 0, false},
		"known from a sign-in, groups are pushed": {func(own *directory.Directory) { observe(t, own, member) },
			true, []directory.Kind{added, changed}, 0, true},
		"known from a sign-in, groups are not pushed": {func(own *directory.Directory) { observe(t, own, member) },
			false, []directory.Kind{added, changed}, 1, true},
		"back after leaving": {func(own *directory.Directory) {
			observe(t, own, ada(directory.SCIM, true, "a"))
			if _, err := own.Remove(t.Context(), subject, directory.SCIM); err != nil {
				t.Fatal(err)
			}
		}, true, []directory.Kind{added, directory.PersonDeprovisioned, changed}, 0, true},
	} {
		areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		people := directorytest.NewPeople()
		rules := directory.Rules{issuer: {Pushed: true, GroupsPushed: test.pushed}}
		own := directory.New(people, directorytest.Vault{}, areas, rules)
		var first wire.Pseudonym
		if test.before != nil {
			test.before(own)
			first = people.All[subject].Pseudonym
		}
		person := enrol(t, own, subject, profile("ada"))
		if person.State != directory.Active || person.Source != directory.SCIM || len(person.Groups) != test.groups ||
			(person.Pseudonym == first) != test.same || !slices.Equal(people.Kinds, test.kinds) {
			t.Errorf("%s: %+v after %v", name, person, people.Kinds)
		}
		if _, err := own.Enrol(t.Context(), subject, profile("ada2")); !errors.Is(err, directory.ErrKnown) {
			t.Errorf("%s, a second time: %v", name, err)
		}
		if names, err := own.Names(t.Context(), &person); err != nil || names.User != "ada" {
			t.Errorf("%s: called %+v, %v", name, names, err)
		}
	}
}

func TestAPushChangesWhatItSays(t *testing.T) {
	own, people := start(t)
	subject := ada("", true).Subject
	observe(t, own, ada(directory.SCIM, true, "a"))
	rename := func(before directory.Profile) (directory.Profile, error) {
		before.Names.Display = "Ada L."
		return before, nil
	}
	// While the push is decided, the person is suspended by somebody else.
	people.Before = func() {
		people.Before = nil
		observe(t, own, ada(directory.SCIM, false, "a"))
	}
	person, err := own.Revise(t.Context(), subject, rename)
	if err != nil || person.State != directory.Suspended || len(person.Groups) != 1 {
		t.Fatalf("changed to %+v, %v", person, err)
	}
	if names, err := own.Names(t.Context(), person); err != nil || names.Display != "Ada L." {
		t.Errorf("called %+v, %v", names, err)
	}
	if again, err := own.Revise(t.Context(), subject, rename); err != nil || again.Version != person.Version {
		t.Errorf("the same push again: %+v, %v", again, err)
	}
	refusal := errors.New("not understood")
	refuse := func(directory.Profile) (directory.Profile, error) { return directory.Profile{}, refusal }
	if _, err := own.Revise(t.Context(), subject, refuse); !errors.Is(err, refusal) ||
		people.All[subject].Version != person.Version {
		t.Errorf("a push that is not understood: %v", err)
	}
	if _, err := own.Revise(t.Context(), grace, rename); !errors.Is(err, directory.ErrUnknown) {
		t.Errorf("somebody unknown: %v", err)
	}
	if _, err := own.Remove(t.Context(), subject, directory.SCIM); err != nil {
		t.Fatal(err)
	}
	if _, err := own.Revise(t.Context(), subject, rename); !errors.Is(err, directory.ErrUnknown) {
		t.Errorf("somebody who has left: %v", err)
	}
}

func TestAManagerIsAPersonOfTheSameIDM(t *testing.T) {
	own, _ := start(t)
	boss := enrol(t, own, grace, profile("grace"))
	stranger := enrol(t, own, directory.Subject{Issuer: issuer + "/2", ID: "1"}, profile("else"))
	person := enrol(t, own, ada("", true).Subject, profile("ada"))
	name := func(manager wire.Pseudonym) wire.Pseudonym {
		t.Helper()
		push := func(before directory.Profile) (directory.Profile, error) {
			before.Manager = manager
			return before, nil
		}
		changed, err := own.Revise(t.Context(), person.Subject, push)
		if err != nil {
			t.Fatal(err)
		}
		return changed.Manager
	}
	if kept := name(boss.Pseudonym); kept != boss.Pseudonym {
		t.Errorf("manager %q", kept)
	}
	for who, manager := range map[string]wire.Pseudonym{
		"nobody": "", "somebody unknown": "p-01h2xcejqtf2nbrexx3vqjhp41", "a person of another IDM": stranger.Pseudonym,
		"the person themself": person.Pseudonym,
	} {
		if kept := name(manager); kept != "" {
			t.Errorf("%s became the manager: %q", who, kept)
		}
	}
	name(boss.Pseudonym)
	if _, err := own.Remove(t.Context(), grace, directory.SCIM); err != nil {
		t.Fatal(err)
	}
	if kept := name(boss.Pseudonym); kept != "" {
		t.Errorf("somebody who has left is the manager: %q", kept)
	}
}

func TestOnlyASignInTellsGroupsThatAreNotPushed(t *testing.T) {
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := directory.Rules{issuer: {Pushed: true}}
	own := directory.New(directorytest.NewPeople(), directorytest.Vault{}, areas, rules)
	first := enrol(t, own, ada("", true).Subject, profile("ada"))
	seen := ada("", true, "a", "b")
	seen.Names.Display = "Somebody else"
	person, _, err := own.SignIn(t.Context(), seen)
	if err != nil || len(person.Groups) != 2 || person.Source != directory.SCIM {
		t.Fatalf("after the sign-in %+v, %v", person, err)
	}
	if names, err := own.Names(t.Context(), person); err != nil || names.Display != "Ada" {
		t.Errorf("a sign-in changed the names of %s to %+v, %v", first.Pseudonym, names, err)
	}
	if person, _, err = own.SignIn(t.Context(), ada("", true)); err != nil || len(person.Groups) != 0 {
		t.Errorf("without groups at the IDM: %+v, %v", person, err)
	}
}

func TestAnIDMFindsItsOwnPeopleOnly(t *testing.T) {
	own, _ := start(t)
	first, other := ada("", true).Subject, directory.Subject{Issuer: issuer + "/2", ID: "7f1c"}
	person := enrol(t, own, first, profile("Ada@example.org"))
	enrol(t, own, other, profile("ada@example.org"))
	enrol(t, own, grace, profile("ada@example.org"))
	found, err := own.ByUser(t.Context(), issuer, "ADA@example.org")
	if err != nil || len(found) != 2 {
		t.Errorf("by user name %+v, %v", found, err)
	}
	found, err = own.BySubject(t.Context(), first)
	if err != nil || len(found) != 1 || found[0].Pseudonym != person.Pseudonym {
		t.Errorf("by subject %+v, %v", found, err)
	}
	if _, err := own.Of(t.Context(), other.Issuer, person.Pseudonym); !errors.Is(err, directory.ErrUnknown) {
		t.Errorf("another IDM gets the person: %v", err)
	}
	if _, err := own.Remove(t.Context(), grace, directory.SCIM); err != nil {
		t.Fatal(err)
	}
	if found, err = own.ByUser(t.Context(), issuer, "ada@example.org"); err != nil || len(found) != 1 {
		t.Errorf("after one has left %+v, %v", found, err)
	}
	all, total, err := own.List(t.Context(), issuer, directory.Page{Limit: 10})
	if err != nil || total != 1 || len(all) != 1 {
		t.Errorf("list %+v of %d, %v", all, total, err)
	}
	if found, err = own.ByUser(t.Context(), issuer, ""); err != nil || len(found) != 0 {
		t.Errorf("without a name %+v, %v", found, err)
	}
}
