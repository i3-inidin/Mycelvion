// What K18 does with the secrets without being asked (K18 LLD part 3, 4.3).

package secrets

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// lookBack is how far a comparison goes back before the newest entry it knows. An entry can be found
	// later than others that are newer, and the clocks behind their times are not the same.
	lookBack = time.Hour
	// notice is how long before its end a credential is reported.
	notice = 14 * 24 * time.Hour
)

// Agenda says what there is to do.
type Agenda interface {
	// Compared returns the time of the newest entry of the evidence chain that K18 has looked at.
	Compared(ctx context.Context) (time.Time, error)
	Move(ctx context.Context, to time.Time) error
	// Over returns the secrets that have an overlap which has ended at a time.
	Over(ctx context.Context, at time.Time) ([]Secret, error)
	// Expiring returns the current versions that expire before a time, the next one first.
	Expiring(ctx context.Context, before time.Time) ([]Expiry, error)
}

// Expiry is the end of a credential that is in use.
type Expiry struct {
	Secret

	Version int
	At      time.Time
}

// Upkeep keeps the secrets in line with the evidence chain and with the time.
type Upkeep struct {
	agenda  Agenda
	records Records
	chain   Chain
}

// NewUpkeep returns the upkeep of some secrets.
func NewUpkeep(agenda Agenda, records Records, chain Chain) *Upkeep {
	return &Upkeep{agenda, records, chain}
}

// Compare destroys the versions that the evidence chain calls destroyed: the database has failed after
// their entry, or a restore has brought them back. Nothing else follows from the chain, because it has
// no value that is lost.
func (u *Upkeep) Compare(ctx context.Context) error {
	known, err := u.agenda.Compared(ctx)
	if err != nil {
		return err
	}
	newest := known
	var ended []Proven
	err = u.chain.Since(ctx, known.Add(-lookBack), func(found Proven) error {
		if found.Time.After(newest) {
			newest = found.Time.Time
		}
		if found.Change == Destruction || found.Change == OverlapEnd {
			ended = append(ended, found)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, found := range ended {
		if err := u.apply(ctx, found); err != nil {
			return err
		}
	}
	if !newest.After(known) {
		return nil
	}
	return u.agenda.Move(ctx, newest)
}

// apply destroys a version that the chain calls destroyed. After a restore a number can come a second
// time, so the entry only counts for a version that was created before it.
func (u *Upkeep) apply(ctx context.Context, proven Proven) error {
	return u.records.Change(ctx, proven.Secret, func(book Book) error {
		versions, err := book.Versions(ctx)
		if err != nil {
			return err
		}
		version := find(versions, proven.Version)
		if version == nil || version.State == Destroyed || proven.Evidence.Sequence < version.Evidence.Sequence {
			return nil
		}
		version.destroy(proven.Time)
		version.DestroyedBy, version.WhyDestroyed = proven.Person, Text{Hash: proven.ReasonHash}
		if err := book.Keep(ctx, *version); err != nil {
			return err
		}
		if proven.Change == OverlapEnd {
			return nil
		}
		return book.Announce(ctx, News{Secret: proven.Secret, Version: version.Number, Change: Destruction})
	})
}

// EndOverlaps destroys the versions whose overlap has ended. Nobody has got their value since then.
func (u *Upkeep) EndOverlaps(ctx context.Context) error {
	over, err := u.agenda.Over(ctx, time.Now())
	if err != nil {
		return err
	}
	for _, secret := range over {
		err := u.records.Change(ctx, secret, func(book Book) error { return u.end(ctx, secret, book) })
		if err != nil {
			return err
		}
	}
	return nil
}

// end destroys the versions of one secret whose overlap has ended.
func (u *Upkeep) end(ctx context.Context, secret Secret, book Book) error {
	versions, err := book.Versions(ctx)
	if err != nil {
		return err
	}
	for index := range versions {
		version := &versions[index]
		if version.State != Overlap || version.isReadable(time.Now()) {
			continue
		}
		entry := Entry{Secret: secret, Version: version.Number, Change: OverlapEnd}
		if _, err := u.chain.Write(ctx, entry); err != nil {
			return err
		}
		version.destroy(wire.Now())
		if err := book.Keep(ctx, *version); err != nil {
			return err
		}
	}
	return nil
}

// Expiring returns the credentials in use that expire soon or have expired.
func (u *Upkeep) Expiring(ctx context.Context) ([]Expiry, error) {
	return u.agenda.Expiring(ctx, time.Now().Add(notice))
}
