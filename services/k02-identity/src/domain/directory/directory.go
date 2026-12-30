// The directory: it compares what the IDM says about a person with what it knows, and saves the
// difference.

package directory

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// attempts is how often a change is decided when others change the same person at the same time.
const attempts = 3

// People is where the directory keeps people.
type People interface {
	// Find returns the person an IDM knows by a subject, or nil.
	Find(ctx context.Context, subject Subject) (*Person, error)
	// Save keeps a change together with everything it leads to: evidence, events and the cut-off of
	// tokens. It returns the person as saved, and ErrMeanwhile when the person was not as in
	// Before any more.
	Save(ctx context.Context, change Change) (*Person, error)
}

// Vault seals the names of people.
type Vault interface {
	// Seal returns the names in sealed form. It returns before itself when that has the same names.
	// A new person, for whom before is nil, gets a key of their own.
	Seal(ctx context.Context, person wire.Pseudonym, names Names, before *SealedNames) (*SealedNames, error)
}

// Directory applies to the people of an installation what their IDM says.
type Directory struct {
	people  People
	vault   Vault
	areas   Areas
	allowed Allowed
}

// New returns the directory.
func New(people People, vault Vault, areas Areas, allowed Allowed) *Directory {
	return &Directory{people: people, vault: vault, areas: areas, allowed: allowed}
}

// SignIn brings the directory in line with what the IDM says about somebody who has just signed in
// there, and returns the person if they may use the platform (K02 LLD 6.2). With an error it returns
// the person as well, if the directory knows them.
func (d *Directory) SignIn(ctx context.Context, seen Observation) (*Person, error) {
	seen.Source, seen.Active = SignIn, true
	known, err := d.people.Find(ctx, seen.Subject)
	switch {
	case err != nil:
		return nil, err
	case known != nil && known.State != Active:
		return known, ErrInactive
	case known == nil && !d.allowed.includes(seen.Subject.Issuer, seen.Groups):
		return nil, ErrNotAllowed
	case known == nil && len(d.areas.Of(seen.Subject.Issuer, seen.Groups)) == 0:
		return nil, ErrNoArea
	}
	person, err := d.Observe(ctx, seen)
	switch {
	case err != nil:
		return known, err
	case person.Source == SignIn && !d.allowed.includes(person.Subject.Issuer, person.Groups):
		return person, ErrNotAllowed
	case len(person.Areas) == 0:
		return person, ErrNoArea
	}
	return person, nil
}

// Observe brings the directory in line with what the IDM says about a person, and returns the person.
// An unknown person gets a pseudonym. When the directory knows everything already, nothing is
// written.
func (d *Directory) Observe(ctx context.Context, seen Observation) (*Person, error) {
	if err := seen.check(); err != nil {
		return nil, err
	}
	return d.change(ctx, seen.Subject, seen.Source, func(before *Person) (*Person, error) {
		if before == nil {
			return d.create(ctx, seen)
		}
		return d.update(ctx, before, seen)
	})
}

// Remove records that the IDM has no such person any more.
func (d *Directory) Remove(ctx context.Context, subject Subject, source Source) (*Person, error) {
	return d.change(ctx, subject, source, func(before *Person) (*Person, error) {
		if before == nil {
			return nil, ErrUnknown
		}
		if before.State == Deprovisioned {
			return before, nil
		}
		after := *before
		after.State = Deprovisioned
		return &after, nil
	})
}

// change lets decide what a person is from now on, and saves it. Decide returns the same person
// when nothing changes. When somebody else was faster, it decides again about the new state, so that
// no change overwrites another one.
func (d *Directory) change(
	ctx context.Context, subject Subject, source Source, decide func(before *Person) (*Person, error),
) (*Person, error) {
	for attempt := 1; ; attempt++ {
		before, err := d.people.Find(ctx, subject)
		if err != nil {
			return nil, err
		}
		after, err := decide(before)
		if err != nil || after == before {
			return after, err
		}
		saved, err := d.people.Save(ctx, Change{Before: before, After: *after, Source: source})
		if attempt == attempts || !errors.Is(err, ErrMeanwhile) {
			return saved, err
		}
	}
}

// create returns a new person.
func (d *Directory) create(ctx context.Context, seen Observation) (*Person, error) {
	made := &Person{Pseudonym: newPseudonym(), Subject: seen.Subject, Source: seen.Source}
	d.apply(made, seen)
	names, err := d.vault.Seal(ctx, made.Pseudonym, seen.Names, nil)
	made.Names = names
	return made, err
}

// update returns a known person after an observation. A sign-in only tells something new about
// somebody whom nobody else keeps current, and it never brings back who was suspended or has left
// (K02 LLD 6.2).
func (d *Directory) update(ctx context.Context, before *Person, seen Observation) (*Person, error) {
	if seen.Source == SignIn && before.State != Active {
		return nil, ErrInactive
	}
	if seen.Source == SignIn && before.Source != SignIn {
		return before, nil
	}
	after := *before
	d.apply(&after, seen)
	if before.Source != SignIn {
		// SCIM and the reconciler look at the same IDM; which of them came last is no change.
		after.Source = before.Source
	}
	names, err := d.vault.Seal(ctx, before.Pseudonym, seen.Names, before.Names)
	if err != nil {
		return nil, err
	}
	after.Names = names
	if after.same(before) {
		return before, nil
	}
	return &after, nil
}

// apply takes over everything an observation says except the names.
func (d *Directory) apply(person *Person, seen Observation) {
	person.State, person.Source = Suspended, seen.Source
	if seen.Active {
		person.State = Active
	}
	person.Groups = slices.Compact(slices.Sorted(slices.Values(seen.Groups)))
	person.Areas = d.areas.Of(seen.Subject.Issuer, person.Groups)
}

// same reports whether two states of a person differ in nothing that is kept.
func (p *Person) same(other *Person) bool {
	return p.State == other.State && p.Source == other.Source && p.Names == other.Names &&
		slices.Equal(p.Groups, other.Groups) && slices.Equal(p.Areas, other.Areas)
}
