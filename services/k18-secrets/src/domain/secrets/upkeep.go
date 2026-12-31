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

// reading is what a comparison finds in the evidence chain.
type reading struct {
	newest time.Time
	// ended are the destructions, in the order of the chain.
	ended []Proven
	// since has for every version that was stored before the reading, by the hash of the entry that proves its
	// creation, which of the destructions is the first after it. It is the first of all when the reading has
	// not met the creation, because then that is further back. If the chain has lost it instead, or its clock was
	// set back, a value in force can be destroyed. The other way round one could stay that was destroyed.
	since map[wire.Hash]int
}

// take looks at the next entry.
func (r *reading) take(found Proven) error {
	if found.Time.After(r.newest) {
		r.newest = found.Time.Time
	}
	switch found.Change {
	case Destruction, OverlapEnd:
		r.ended = append(r.ended, found)
	case Creation, Rotation:
		if _, stored := r.since[found.Evidence.Hash]; stored {
			r.since[found.Evidence.Hash] = len(r.ended)
		}
	}
	return nil
}

// concerns reports whether a destruction comes after the creation of a version. The numbers of the two entries
// do not say so, because they begin again in a new epoch. A version that was stored during the reading waits
// for the next one.
func (r *reading) concerns(destruction int, version *Version) bool {
	first, stored := r.since[version.Evidence.Hash]
	return stored && destruction >= first
}

// Compare destroys the versions that the evidence chain calls destroyed: the database has failed after
// their entry, or a restore has brought them back. Nothing else follows from the chain, because it has
// no value that is lost.
func (u *Upkeep) Compare(ctx context.Context) error {
	known, err := u.agenda.Compared(ctx)
	if err != nil {
		return err
	}
	// The database comes first: the chain then has the creation of every version that is found here.
	stored, err := u.records.All(ctx, "")
	if err != nil {
		return err
	}
	read := &reading{newest: known, since: map[wire.Hash]int{}}
	for _, secret := range stored {
		for _, version := range secret.Versions {
			read.since[version.Evidence.Hash] = 0
		}
	}
	if err := u.chain.Since(ctx, known.Add(-lookBack), read.take); err != nil {
		return err
	}
	for index := range read.ended {
		if err := u.apply(ctx, read, index); err != nil {
			return err
		}
	}
	if !read.newest.After(known) {
		return nil
	}
	return u.agenda.Move(ctx, read.newest)
}

// apply destroys a version that the chain calls destroyed. After a restore a number can come a second
// time, so the entry only counts for a version that was created before it.
func (u *Upkeep) apply(ctx context.Context, read *reading, destruction int) error {
	proven := read.ended[destruction]
	return u.records.Change(ctx, proven.Secret, func(book Book) error {
		versions, err := book.Versions(ctx)
		if err != nil {
			return err
		}
		version := find(versions, proven.Version)
		if version == nil || version.State == Destroyed || !read.concerns(destruction, version) {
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
