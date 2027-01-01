// The directory: it compares what the IDM says about a person with what it knows, and saves the
// difference.

package directory

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Purpose is the purpose of what K02 does on its own account to follow an IDM (contract
// k03.catalogues.v1).
const Purpose = "system.provisioning"

// attempts is how often a change is decided when others change the same person at the same time.
const attempts = 3

// People is where the directory keeps people.
type People interface {
	// Find returns the person an IDM knows by a subject, or nil.
	Find(ctx context.Context, subject Subject) (*Person, error)
	// Get returns the person behind a pseudonym, or nil.
	Get(ctx context.Context, pseudonym wire.Pseudonym) (*Person, error)
	// Indexed returns the people of an issuer whose names have an index, and who have not left.
	Indexed(ctx context.Context, issuer string, index []byte) ([]Person, error)
	// List returns some people of an issuer who have not left, in a fixed order, and how many there are.
	List(ctx context.Context, issuer string, page Page) ([]Person, int, error)
	// Save keeps a change together with everything it leads to: evidence, events and the cut-off of
	// tokens. It returns the person as saved, and ErrMeanwhile when the person was not as in
	// Before any more.
	Save(ctx context.Context, change Change) (*Person, error)
}

// Vault seals the names of people.
type Vault interface {
	// Seal returns the names of a person in sealed form. It returns the present ones when they are the
	// same. A new person, who has none, gets a key of their own.
	Seal(ctx context.Context, person *Person, names Names) (*SealedNames, error)
	// Open returns the names of a person.
	Open(ctx context.Context, person *Person) (Names, error)
	// Index returns what finds a user name of an issuer, written in any case.
	Index(ctx context.Context, issuer, user string) ([]byte, error)
}

// Directory applies to the people of an installation what their IDM says.
type Directory struct {
	people People
	vault  Vault
	areas  Areas
	rules  Rules
}

// New returns the directory.
func New(people People, vault Vault, areas Areas, rules Rules) *Directory {
	return &Directory{people: people, vault: vault, areas: areas, rules: rules}
}

// SignIn brings the directory in line with what the IDM says about somebody who has just signed in
// there, and returns the person if they may use the platform (K02 LLD 6.2). With an error it returns
// the person as well, if the directory knows them. Unnamed says that a known person keeps the names that
// the directory had, because their key is halted; everything else is up to date and decided as always.
func (d *Directory) SignIn(ctx context.Context, seen Observation) (person *Person, unnamed bool, err error) {
	seen.Source, seen.Active = SignIn, true
	known, err := d.people.Find(ctx, seen.Subject)
	switch {
	case err != nil:
		return nil, false, err
	case known != nil && known.State != Active:
		return known, false, ErrInactive
	case known == nil && !d.rules.allow(seen.Subject.Issuer, seen.Groups):
		return nil, false, ErrNotAllowed
	case known == nil && len(d.areas.Of(seen.Subject.Issuer, seen.Groups)) == 0:
		return nil, false, ErrNoArea
	}
	person, err = d.Observe(ctx, seen)
	unnamed = person != nil && errors.Is(err, ErrNamesHalted)
	switch {
	case err != nil && !unnamed:
		return known, false, err
	case d.rules.keeper(person) == SignIn && !d.rules.allow(person.Subject.Issuer, person.Groups):
		return person, unnamed, ErrNotAllowed
	case len(person.Areas) == 0:
		return person, unnamed, ErrNoArea
	}
	return person, unnamed, nil
}

// Observe brings the directory in line with what the IDM says about a person, and returns the person.
// An unknown person gets a pseudonym. When the directory knows everything already, nothing is
// written. With ErrNamesHalted it returns a known person, who has kept their names.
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
	return d.change(ctx, subject, source, d.leave)
}

// leave returns a person who is not at the IDM any more.
func (d *Directory) leave(before *Person) (*Person, error) {
	if before == nil {
		return nil, ErrUnknown
	}
	if before.State == Deprovisioned {
		return before, nil
	}
	after := *before
	after.State, after.Manager = Deprovisioned, ""
	d.join(&after, nil)
	return &after, nil
}

// change lets decide what a person is from now on, and saves it. Decide returns the same person
// when nothing changes. When somebody else was faster, it decides again about the new state, so that
// no change overwrites another one. With ErrNamesHalted it can return as much of the change as needs no
// names: that is saved, and the caller gets the error as well, because the rest is still to come.
func (d *Directory) change(
	ctx context.Context, subject Subject, source Source, decide func(before *Person) (*Person, error),
) (*Person, error) {
	for attempt := 1; ; attempt++ {
		before, err := d.people.Find(ctx, subject)
		if err != nil {
			return nil, err
		}
		after, halted := decide(before)
		if after == nil || after == before || halted != nil && !errors.Is(halted, ErrNamesHalted) {
			return after, halted
		}
		saved, err := d.people.Save(ctx, Change{Before: before, After: *after, Source: source})
		if err == nil {
			return saved, halted
		}
		if attempt == attempts || !errors.Is(err, ErrMeanwhile) {
			return saved, err
		}
	}
}

// create returns a new person.
func (d *Directory) create(ctx context.Context, seen Observation) (*Person, error) {
	made := &Person{Pseudonym: NewPseudonym("p"), Subject: seen.Subject, Source: seen.Source}
	made.setActive(seen.Active)
	d.join(made, seen.Groups)
	var err error
	if made.Names, err = d.vault.Seal(ctx, made, seen.Names); err != nil {
		return nil, err
	}
	return made, nil
}

// update returns a known person after an observation. A sign-in never brings back who was suspended or
// has left (K02 LLD 6.2). About somebody whom SCIM or a listing keeps current it tells at most the groups,
// if nobody else does.
func (d *Directory) update(ctx context.Context, before *Person, seen Observation) (*Person, error) {
	after, rule := *before, d.rules[before.Subject.Issuer]
	switch {
	case seen.Source == SignIn && before.State != Active:
		return nil, ErrInactive
	case seen.Source == SignIn && d.rules.keeper(before) != SignIn:
		if !rule.GroupsPushed && !rule.Listed {
			d.join(&after, seen.Groups)
		}
		return after.or(before), nil
	}
	after.Source = seen.Source
	after.setActive(seen.Active)
	d.join(&after, seen.Groups)
	return d.name(ctx, before, &after, seen.Names)
}

// name completes a change of a known person with the names that the IDM says. While their key is halted the
// person keeps the old ones, and ErrNamesHalted comes with the change.
func (d *Directory) name(ctx context.Context, before, after *Person, names Names) (*Person, error) {
	sealed, err := d.vault.Seal(ctx, before, names)
	switch {
	case errors.Is(err, ErrNamesHalted):
		sealed = before.Names
	case err != nil:
		return nil, err
	}
	after.Names = sealed
	return after.or(before), err
}

// setActive says whether the person may use the platform.
func (p *Person) setActive(active bool) {
	p.State = Suspended
	if active {
		p.State = Active
	}
}

// join puts a person into exactly these groups, and into the areas to which they lead.
func (d *Directory) join(person *Person, groups []string) {
	person.Groups = slices.Compact(slices.Sorted(slices.Values(groups)))
	person.Areas = d.areas.Of(person.Subject.Issuer, person.Groups)
}

// or returns the state before a change when the new one differs in nothing that is kept.
func (p *Person) or(before *Person) *Person {
	if p.State == before.State && p.Source == before.Source && p.Names == before.Names &&
		p.Manager == before.Manager && slices.Equal(p.Groups, before.Groups) && slices.Equal(p.Areas, before.Areas) {
		return before
	}
	return p
}
