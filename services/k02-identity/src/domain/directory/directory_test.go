// Tests of the rules for people and areas, with people in memory (K02 LLD 3 and 6).

package directory_test

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const issuer = "https://idm.example.org"

// memory keeps people and the kinds of their changes.
type memory struct {
	people map[directory.Subject]directory.Person
	kinds  []directory.Kind
	// before runs ahead of every Save, to change something at the same time.
	before func()
}

// Find implements directory.People.
func (m *memory) Find(_ context.Context, subject directory.Subject) (*directory.Person, error) {
	person, known := m.people[subject]
	if !known {
		return nil, nil
	}
	return &person, nil
}

// Save implements directory.People.
func (m *memory) Save(_ context.Context, change directory.Change) (*directory.Person, error) {
	if m.before != nil {
		m.before()
	}
	known, version := m.people[change.After.Subject], int64(0)
	if change.Before != nil {
		version = change.Before.Version
	}
	if known.Version != version {
		return nil, directory.ErrMeanwhile
	}
	change.After.Version++
	m.people[change.After.Subject] = change.After
	m.kinds = append(m.kinds, change.Kinds()...)
	return &change.After, nil
}

// plain is a vault that seals nothing.
type plain struct{ failure error }

// Seal implements directory.Vault.
func (p plain) Seal(
	_ context.Context, _ wire.Pseudonym, names directory.Names, before *directory.SealedNames,
) (*directory.SealedNames, error) {
	if before != nil && string(before.Data) == names.Display {
		return before, p.failure
	}
	return &directory.SealedNames{Data: []byte(names.Display)}, p.failure
}

// start returns a directory with one area and one allowed group, and its memory.
func start(t *testing.T) (*directory.Directory, *memory) {
	t.Helper()
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people := &memory{people: map[directory.Subject]directory.Person{}}
	return directory.New(people, plain{}, areas, directory.Allowed{issuer: {"g-staff"}}), people
}

// ada returns what a source says about one person.
func ada(source directory.Source, active bool, groups ...string) directory.Observation {
	return directory.Observation{
		Subject: directory.Subject{Issuer: issuer, ID: "7f1c"}, Source: source, Active: active,
		Names: directory.Names{Display: "Ada"}, Groups: groups,
	}
}

// observe fails the test when an observation is refused.
func observe(t *testing.T, own *directory.Directory, seen directory.Observation) directory.Person {
	t.Helper()
	person, err := own.Observe(t.Context(), seen)
	if err != nil {
		t.Fatal(err)
	}
	return *person
}

func TestOnlyTheSubjectSaysWhoSomebodyIs(t *testing.T) {
	own, _ := start(t)
	first := observe(t, own, ada(directory.SCIM, true))
	renamed := ada(directory.SCIM, true)
	renamed.Names.Display = "Ada L."
	if again := observe(t, own, renamed); again.Pseudonym != first.Pseudonym || string(again.Names.Data) != "Ada L." {
		t.Errorf("a new name made %s out of %s", again.Pseudonym, first.Pseudonym)
	}
	for _, other := range []directory.Subject{{Issuer: issuer, ID: "7f1d"}, {Issuer: issuer + "/2", ID: "7f1c"}} {
		seen := ada(directory.SCIM, true)
		seen.Subject = other
		if person := observe(t, own, seen); person.Pseudonym == first.Pseudonym {
			t.Errorf("%v is the same person", other)
		}
	}
}

func TestAPseudonymIsRandom(t *testing.T) {
	form, seen := regexp.MustCompile(`^p-[0-9a-hjkmnp-tv-z]{26}$`), map[wire.Pseudonym]bool{}
	for range 1000 {
		own, _ := start(t)
		person := observe(t, own, ada(directory.SCIM, true))
		if !form.MatchString(string(person.Pseudonym)) || seen[person.Pseudonym] {
			t.Fatalf("pseudonym %q", person.Pseudonym)
		}
		seen[person.Pseudonym] = true
	}
}

func TestWhatFollowsFromAnObservation(t *testing.T) {
	scim, signIn, reconcile := directory.SCIM, directory.SignIn, directory.Reconcile
	added, changed := directory.PersonProvisioned, directory.PersonChanged
	suspended := directory.PersonSuspended
	for name, test := range map[string]struct {
		seen   []directory.Observation
		kinds  []directory.Kind
		state  directory.State
		source directory.Source
		groups int
	}{
		"repeated": {[]directory.Observation{ada(scim, true, "a"), ada(scim, true, "a")},
			[]directory.Kind{added}, directory.Active, scim, 1},
		"same groups in another order": {
			[]directory.Observation{ada(scim, true, "a", "b"), ada(scim, true, "b", "a", "b")},
			[]directory.Kind{added}, directory.Active, scim, 2},
		"arrives inactive": {[]directory.Observation{ada(scim, false)},
			[]directory.Kind{added, suspended}, directory.Suspended, scim, 0},
		"disabled and enabled": {[]directory.Observation{ada(scim, true), ada(scim, false), ada(scim, true)},
			[]directory.Kind{added, suspended, changed}, directory.Active, scim, 0},
		"later sign-in with other groups": {
			[]directory.Observation{ada(signIn, true, "a"), ada(signIn, true, "b", "c")},
			[]directory.Kind{added, changed}, directory.Active, signIn, 2},
		"sign-in of somebody whom SCIM knows": {[]directory.Observation{ada(scim, true, "a"), ada(signIn, true)},
			[]directory.Kind{added}, directory.Active, scim, 1},
		"SCIM takes over": {[]directory.Observation{ada(signIn, true, "a"), ada(scim, true, "a")},
			[]directory.Kind{added, changed}, directory.Active, scim, 1},
		"reconciler sees the same as SCIM": {[]directory.Observation{ada(scim, true, "a"), ada(reconcile, true, "a")},
			[]directory.Kind{added}, directory.Active, scim, 1},
		"reconciler corrects SCIM": {[]directory.Observation{ada(scim, true, "a"), ada(reconcile, false, "a")},
			[]directory.Kind{added, suspended}, directory.Suspended, scim, 1},
	} {
		t.Run(name, func(t *testing.T) {
			own, people := start(t)
			var last directory.Person
			for _, seen := range test.seen {
				last = observe(t, own, seen)
			}
			if !slices.Equal(people.kinds, test.kinds) || last.State != test.state || last.Source != test.source ||
				len(last.Groups) != test.groups {
				t.Errorf("changes %v, %s from %s with groups %v", people.kinds, last.State, last.Source, last.Groups)
			}
		})
	}
}

func TestASignInBringsNobodyBack(t *testing.T) {
	for name, end := range map[string]func(own *directory.Directory) error{
		"suspended": func(own *directory.Directory) error {
			_, err := own.Observe(t.Context(), ada(directory.SCIM, false))
			return err
		},
		"left": func(own *directory.Directory) error {
			_, err := own.Remove(t.Context(), ada(directory.SCIM, true).Subject, directory.SCIM)
			return err
		},
	} {
		own, people := start(t)
		observe(t, own, ada(directory.SignIn, true))
		if err := end(own); err != nil {
			t.Fatal(err)
		}
		changes := len(people.kinds)
		if _, err := own.Observe(t.Context(), ada(directory.SignIn, true)); !errors.Is(err, directory.ErrInactive) {
			t.Errorf("%s: %v", name, err)
		}
		if len(people.kinds) != changes {
			t.Errorf("%s: the sign-in changed something", name)
		}
	}
}

func TestSomebodyWhoLeftStaysUnderTheSamePseudonym(t *testing.T) {
	own, people := start(t)
	first := observe(t, own, ada(directory.SCIM, true))
	for range 2 {
		gone, err := own.Remove(t.Context(), first.Subject, directory.Reconcile)
		if err != nil || gone.State != directory.Deprovisioned || gone.Pseudonym != first.Pseudonym {
			t.Fatalf("after leaving: %+v, %v", gone, err)
		}
	}
	if back := observe(t, own, ada(directory.SCIM, true)); back.Pseudonym != first.Pseudonym {
		t.Error("the person came back as somebody else")
	}
	expected := []directory.Kind{directory.PersonProvisioned, directory.PersonDeprovisioned, directory.PersonChanged}
	if !slices.Equal(people.kinds, expected) {
		t.Errorf("changes %v", people.kinds)
	}
	unknown := directory.Subject{Issuer: issuer, ID: "nobody"}
	if _, err := own.Remove(t.Context(), unknown, directory.SCIM); !errors.Is(err, directory.ErrUnknown) {
		t.Errorf("an unknown person left: %v", err)
	}
}

func TestAChangeAtTheSameTimeIsNotOverwritten(t *testing.T) {
	own, people := start(t)
	observe(t, own, ada(directory.SCIM, true))
	people.before = func() {
		people.before = nil
		observe(t, own, ada(directory.SCIM, false))
	}
	if person := observe(t, own, ada(directory.SCIM, true, "a")); person.Version != 3 {
		t.Errorf("version %d", person.Version)
	}
	others := 0
	people.before = func() {
		others++
		other := people.people[ada(directory.SCIM, true).Subject]
		other.Version++
		people.people[other.Subject] = other
	}
	if _, err := own.Observe(t.Context(), ada(directory.SCIM, true, "b")); !errors.Is(err, directory.ErrMeanwhile) {
		t.Errorf("after %d attempts: %v", others, err)
	}
}

func TestWhatCannotBeUsedChangesNothing(t *testing.T) {
	own, people := start(t)
	for name, spoil := range map[string]func(seen *directory.Observation){
		"no subject":        func(seen *directory.Observation) { seen.Subject.ID = "" },
		"no issuer":         func(seen *directory.Observation) { seen.Subject.Issuer = "" },
		"long subject":      func(seen *directory.Observation) { seen.Subject.ID = strings.Repeat("x", 256) },
		"control character": func(seen *directory.Observation) { seen.Subject.ID = "a\nb" },
		"empty group":       func(seen *directory.Observation) { seen.Groups = []string{""} },
		"too many groups":   func(seen *directory.Observation) { seen.Groups = make([]string, 2001) },
		"broken name":       func(seen *directory.Observation) { seen.Names.Display = "\xff" },
	} {
		seen := ada(directory.SCIM, true)
		spoil(&seen)
		if _, err := own.Observe(t.Context(), seen); !errors.Is(err, directory.ErrUnusable) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(people.people) != 0 {
		t.Errorf("%d people", len(people.people))
	}
}

func TestWithoutASealedNameNobodyIsKept(t *testing.T) {
	areas, err := directory.NewAreas([]wire.Area{"default"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	people, failure := &memory{people: map[directory.Subject]directory.Person{}}, errors.New("no key")
	own := directory.New(people, plain{failure}, areas, nil)
	_, err = own.Observe(t.Context(), ada(directory.SCIM, true))
	if !errors.Is(err, failure) || len(people.people) != 0 {
		t.Errorf("%d people, %v", len(people.people), err)
	}
}
