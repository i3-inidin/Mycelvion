// What a listing of the IDM says about its people (K02 LLD 6.3).

package directory

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Listing is what counts for everybody in one listing of an IDM.
type Listing struct {
	// Began is a time of the database before the IDM was asked. Whoever has changed since stays as they
	// are, because what changed them may be newer than the listing.
	Began time.Time
	// Held are groups whose members stay in them although the listing does not name them any more.
	Held map[string]bool
}

// Follow brings the directory in line with what a listing says about a person, and reports whether that
// has changed anything. Somebody who is not here comes in if they are active and in an allowed group. With
// ErrNamesHalted everything but the names is as listed; somebody new is not in then.
func (d *Directory) Follow(ctx context.Context, seen Observation, listing Listing) (bool, error) {
	seen.Source = Reconcile
	if err := seen.check(); err != nil {
		return false, err
	}
	return d.correct(ctx, seen.Subject, func(before *Person) (*Person, error) {
		switch {
		case before == nil && seen.Active && d.rules.allow(seen.Subject.Issuer, seen.Groups):
			return d.create(ctx, seen)
		case before == nil || before.Updated.After(listing.Began):
			return before, nil
		}
		now := seen
		now.Groups = append(slices.Clone(seen.Groups), before.among(listing.Held)...)
		return d.follow(ctx, before, now)
	})
}

// among returns those groups of a person that are among the given ones.
func (p *Person) among(groups map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(p.Groups), func(group string) bool { return !groups[group] })
}

// follow returns a known person after a listing. From somebody whom SCIM keeps it only takes away: an
// IDM can push that a person may not use the platform any more, and still have them in its listing.
func (d *Directory) follow(ctx context.Context, before *Person, seen Observation) (*Person, error) {
	after, pushed := *before, d.rules.keeper(before) == SCIM
	allowed := seen.Active && d.rules.allow(seen.Subject.Issuer, seen.Groups)
	if before.Left() && (pushed || !allowed) {
		return before, nil
	}
	d.join(&after, seen.Groups)
	if pushed {
		if !seen.Active {
			after.State = Suspended
		}
		return after.or(before), nil
	}
	after.Source = Reconcile
	after.setActive(allowed)
	names, err := d.vault.Seal(ctx, before, seen.Names)
	switch {
	case errors.Is(err, ErrNamesHalted):
		names = before.Names
	case err != nil:
		return nil, err
	}
	after.Names = names
	return after.or(before), err
}

// Dismiss records that the IDM does not have a person any more, and reports whether that is new.
func (d *Directory) Dismiss(ctx context.Context, subject Subject) (bool, error) {
	changed, err := d.correct(ctx, subject, d.leave)
	if errors.Is(err, ErrUnknown) {
		return false, nil
	}
	return changed, err
}

// correct changes a person because of a listing, and reports whether that has changed anything.
func (d *Directory) correct(
	ctx context.Context, subject Subject, decide func(before *Person) (*Person, error),
) (bool, error) {
	changed := false
	_, err := d.change(ctx, subject, Reconcile, func(before *Person) (*Person, error) {
		after, err := decide(before)
		changed = after != nil && after != before
		return after, err
	})
	return changed && (err == nil || errors.Is(err, ErrNamesHalted)), err
}

// Mapped returns the groups of an IDM that the configuration names, in alphabetical order.
func (d *Directory) Mapped(issuer string) []string {
	named := slices.Concat(d.rules[issuer].Allowed, d.rules[issuer].Entitled)
	for place := range d.areas.groups {
		if place[0] == issuer {
			named = append(named, place[1])
		}
	}
	slices.Sort(named)
	return slices.Compact(named)
}
