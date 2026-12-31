// What an IDM pushes about its people over SCIM (K02 LLD 6.1).

package directory

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Page is a part of a list.
type Page struct{ Skip, Limit int }

// Profile is what an IDM pushes about a person. Their groups are pushed on their own.
type Profile struct {
	// Active is nil when the push does not say whether the person may use the platform.
	Active  *bool
	Names   Names
	Manager wire.Pseudonym
}

// Enrol brings in somebody whom an IDM has created. Somebody whom a sign-in or a listing has
// brought is taken over, and somebody who had left comes back, each under the same pseudonym. The profile
// always says whether they are active. Whom
// SCIM has brought already is ErrKnown: two people with the same subject must never become one. While the key
// of the names is halted, only a suspension has its effect at once. The person is not taken over then, because
// the IDM sends the same again and must not get ErrKnown.
func (d *Directory) Enrol(ctx context.Context, subject Subject, profile Profile) (*Person, error) {
	if err := subject.check(); err != nil {
		return nil, err
	}
	return d.change(ctx, subject, SCIM, func(before *Person) (*Person, error) {
		switch {
		case before == nil:
			before = &Person{Pseudonym: NewPseudonym("p"), Subject: subject}
		case before.Source == SCIM && !before.Left():
			return nil, ErrKnown
		}
		after, err := d.describe(ctx, before, profile)
		if errors.Is(err, ErrNamesHalted) && before.State == Active && profile.suspends() {
			suspended := *before
			suspended.State = Suspended
			return &suspended, err
		}
		return after, err
	})
}

// Revise lets an IDM change one of its people. The function gets what the directory knows and returns
// what holds from now on. It is asked again when somebody else changed the person meanwhile. While the key of
// the names is halted it gets no names, and only a suspension has its effect at once. SCIM keeps the person from
// then on, so that no listing takes the suspension back. A push that does not say whether the person is active
// leaves a suspension with whoever has made it.
func (d *Directory) Revise(
	ctx context.Context, subject Subject, revise func(Profile) (Profile, error),
) (*Person, error) {
	return d.change(ctx, subject, SCIM, func(before *Person) (*Person, error) {
		if before == nil || before.Left() {
			return nil, ErrUnknown
		}
		names, err := d.vault.Open(ctx, before)
		if err != nil && !errors.Is(err, ErrNamesHalted) {
			return nil, err
		}
		profile, refused := revise(Profile{Names: names, Manager: before.Manager})
		if refused != nil {
			return nil, refused
		}
		after := before
		if err == nil {
			after, err = d.describe(ctx, before, profile)
		}
		if errors.Is(err, ErrNamesHalted) && profile.suspends() {
			after = d.taken(before)
			after.State = Suspended
			return after.or(before), err
		}
		return after, err
	})
}

// suspends reports whether a push takes the platform from the person.
func (p Profile) suspends() bool {
	return p.Active != nil && !*p.Active
}

// taken returns a person whom SCIM keeps current from now on. If only the IDM tells the groups from now on,
// those that came on another way end here: the IDM pushes the right ones again, and a group that it does not
// push would otherwise stay for ever.
func (d *Directory) taken(before *Person) *Person {
	after, groups, rule := *before, before.Groups, d.rules[before.Subject.Issuer]
	if before.Source != SCIM && rule.GroupsPushed && !rule.Listed {
		groups = nil
	}
	d.join(&after, groups)
	after.Source = SCIM
	return &after
}

// describe returns a person after a push. If the push does not say whether they are active, SCIM does not take
// over somebody whom a listing has suspended: from then on the listing could not end the suspension any more.
func (d *Directory) describe(ctx context.Context, before *Person, profile Profile) (*Person, error) {
	if err := profile.Names.check(); err != nil {
		return nil, err
	}
	after := d.taken(before)
	switch {
	case profile.Active != nil:
		after.setActive(*profile.Active)
	case before.State == Suspended && before.Source != SCIM:
		after = new(*before)
	}
	var err error
	if after.Manager, err = d.managerOf(ctx, before, profile.Manager); err != nil {
		return nil, err
	}
	if after.Names, err = d.vault.Seal(ctx, before, profile.Names); err != nil {
		return nil, err
	}
	return after.or(before), nil
}

// managerOf returns the manager that an IDM names, if they are one of its people here. Nobody is their
// own manager, because a manager may approve what somebody else asks for.
func (d *Directory) managerOf(ctx context.Context, person *Person, named wire.Pseudonym) (wire.Pseudonym, error) {
	if named == "" || named == person.Pseudonym {
		return "", nil
	}
	_, err := d.Of(ctx, person.Subject.Issuer, named)
	if errors.Is(err, ErrUnknown) {
		return "", nil
	}
	return named, err
}

// Of returns a person of an IDM who has not left.
func (d *Directory) Of(ctx context.Context, issuer string, id wire.Pseudonym) (*Person, error) {
	found, err := d.people.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil || found.Subject.Issuer != issuer || found.Left() {
		return nil, ErrUnknown
	}
	return found, nil
}

// BySubject returns the person whom an IDM knows by a subject, if they have not left.
func (d *Directory) BySubject(ctx context.Context, subject Subject) ([]Person, error) {
	found, err := d.people.Find(ctx, subject)
	if err != nil || found == nil || found.Left() {
		return nil, err
	}
	return []Person{*found}, nil
}

// ByUser returns the people of an IDM with a user name. An IDM may give a name to somebody else after a
// while, so there can be more than one.
func (d *Directory) ByUser(ctx context.Context, issuer, user string) ([]Person, error) {
	index, err := d.vault.Index(ctx, issuer, user)
	if err != nil || index == nil {
		return nil, err
	}
	return d.people.Indexed(ctx, issuer, index)
}

// List returns some people of an IDM who have not left, and how many there are.
func (d *Directory) List(ctx context.Context, issuer string, page Page) ([]Person, int, error) {
	return d.people.List(ctx, issuer, page)
}

// Names returns what the IDM calls a person.
func (d *Directory) Names(ctx context.Context, person *Person) (Names, error) {
	return d.vault.Open(ctx, person)
}
