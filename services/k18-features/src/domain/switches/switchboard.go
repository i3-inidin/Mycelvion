// Package switches has the rules for the features whose use may be legally restricted (K18 LLD
// part 2, ADR-0028): a release says which there are, the operator says in which areas they are on, and
// the evidence chain decides what the state is. It reads and writes nothing itself; its interfaces do
// that.
package switches

import (
	"context"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// overlap is how far a comparison goes back before the newest entry it knows. An entry can be found
	// later than others that are newer, and the clocks behind their times are not the same.
	overlap = time.Hour
	// areasAtOnce bounds the areas of one entry; the contract has the same limit.
	areasAtOnce = 100
)

// Position is how far the stored state has come.
type Position struct {
	// Version is the number of the newest change in the installation.
	Version int64
	// Catalogue is the version of the newest catalogue that a release has brought, Known are its
	// features. Both are empty before the first start.
	Catalogue string
	Known     []string
	// Compared is the time of the newest entry of the evidence chain that K18 has looked at.
	Compared time.Time
}

// Book is the stored state inside of one change. Nobody else changes anything until it ends, and what
// it writes takes effect together or not at all.
type Book interface {
	Position(ctx context.Context) (Position, error)
	Move(ctx context.Context, to Position) error
	// Has reports whether the change is stored whose entry in the evidence chain has a hash. The number of an
	// entry says nothing here, because numbers begin again in a new epoch of the chain.
	Has(ctx context.Context, entry wire.Hash) (bool, error)
	// Later returns the stored changes of a feature from a version on, each with its kind and its areas.
	Later(ctx context.Context, feature string, version int64) ([]Change, error)
	// Keep stores a change and announces it to the other components. An activation without an area changes
	// nothing, so nobody has to hear of it.
	Keep(ctx context.Context, change Change) error
	// AreasWith returns the areas in which a feature is on.
	AreasWith(ctx context.Context, feature string) ([]wire.Area, error)
	// KeepChallenge stores a prepared activation, or how far it has come since.
	KeepChallenge(ctx context.Context, challenge *Challenge) error
	Archive
}

// Books opens the stored state for one change after the other.
type Books interface {
	Open(ctx context.Context, work func(book Book) error) error
}

// Chain is the evidence chain with the entries k18.feature.
type Chain interface {
	// Write returns when the chain has confirmed the entry.
	Write(ctx context.Context, entry Entry) (wire.EvidenceRef, error)
	// Since gives take every entry since a time, in the order of the chain and over all of its epochs.
	Since(ctx context.Context, since time.Time, take func(found Change) error) error
}

// Switchboard makes the changes, one at a time.
type Switchboard struct {
	catalogue *Catalogue
	books     Books
	chain     Chain
}

// New returns the switchboard of an installation that runs a release.
func New(catalogue *Catalogue, books Books, chain Chain) *Switchboard {
	return &Switchboard{catalogue, books, chain}
}

// Compare brings the stored state up to the evidence chain (K18 LLD part 2, 4.5).
func (s *Switchboard) Compare(ctx context.Context) error {
	return s.change(ctx, func(*session) error { return nil })
}

// Adopt compares as well, and then brings the known features in line with the release: new ones are
// added, and what the release no longer has is switched off before it is forgotten. A release with an
// older catalogue changes nothing, so that going back to it destroys no decision.
func (s *Switchboard) Adopt(ctx context.Context) error {
	return s.change(ctx, func(now *session) error { return now.adopt(ctx) })
}

// change runs work on the state that the evidence chain has, while nobody else changes anything.
func (s *Switchboard) change(ctx context.Context, work func(now *session) error) error {
	return s.books.Open(ctx, func(book Book) error {
		position, err := book.Position(ctx)
		if err != nil {
			return err
		}
		now := &session{s, book, position}
		if err := now.compare(ctx); err != nil {
			return err
		}
		if err := work(now); err != nil {
			return err
		}
		return book.Move(ctx, now.position)
	})
}

// session is one change while it is open.
type session struct {
	*Switchboard

	book     Book
	position Position
}

// compare takes over every change that the evidence chain has and the stored state has not: one whose
// confirmation got lost, or one that a restore has lost. The entry decides, not what became of the
// call that wrote it.
func (n *session) compare(ctx context.Context) error {
	newest := n.position.Compared
	var found []Change
	err := n.chain.Since(ctx, newest.Add(-overlap), func(each Change) error {
		if each.Time.After(newest) {
			newest = each.Time.Time
		}
		if each.Kind.changes() {
			found = append(found, each)
		}
		return nil
	})
	if err != nil {
		return err
	}
	missing, err := n.missing(ctx, found)
	if err != nil {
		return err
	}
	for _, each := range missing {
		if err := n.take(ctx, each); err != nil {
			return err
		}
	}
	n.position.Compared = newest
	return nil
}

// missing returns those changes that are not stored, in their order. An activation has only the areas in which
// nothing stored has come after it: its number will be the highest, so it would switch the feature on again. The
// chain says what has come after it, and so does the version that its entry names, because the chain can have lost
// the later entry. When late entries come to light one by one, the version can also be that of an earlier change;
// then the feature stays off, which is the safe side. An activation is stored without any area as well, so that no
// later comparison looks at it again.
func (n *session) missing(ctx context.Context, found []Change) ([]Change, error) {
	var missing []Change
	after := changed{}
	for _, each := range slices.Backward(found) {
		stored, err := n.book.Has(ctx, each.Evidence.Hash)
		if err != nil {
			return nil, err
		}
		if stored {
			after.add(each)
			continue
		}
		if each.Kind == Activated {
			later, err := n.book.Later(ctx, each.Feature, each.StateVersion)
			if err != nil {
				return nil, err
			}
			for _, one := range later {
				after.add(one)
			}
			each.Areas = slices.DeleteFunc(slices.Clone(each.Areas), func(area wire.Area) bool {
				return after.has(each.Feature, area)
			})
		}
		missing = append(missing, each)
	}
	slices.Reverse(missing)
	return missing, nil
}

// take stores a change that is in the evidence chain. Its number is higher than all before it: other
// components take a lower one for outdated. Only an entry that arrived late gets another number than
// it says.
func (n *session) take(ctx context.Context, proven Change) error {
	proven.StateVersion = max(proven.StateVersion, n.position.Version+1)
	n.position.Version = proven.StateVersion
	if proven.Kind == Added && !slices.Contains(n.position.Known, proven.Feature) {
		n.position.Known = append(n.position.Known, proven.Feature)
	}
	return n.book.Keep(ctx, proven)
}

// prove writes a change into the evidence chain and stores it only when the chain has it (I-03).
func (n *session) prove(ctx context.Context, entry Entry, by Decision) error {
	entry.StateVersion, entry.CatalogueVersion = n.position.Version+1, n.catalogue.Version
	entry.ReasonHash = by.Reason.Hash
	evidence, err := n.chain.Write(ctx, entry)
	if err != nil {
		return err
	}
	return n.take(ctx, Change{Entry: entry, Decision: by, Evidence: evidence, Time: wire.Now()})
}

// adopt brings the known features in line with the release.
func (n *session) adopt(ctx context.Context) error {
	older, err := n.catalogue.olderThan(n.position.Catalogue)
	if err != nil || older {
		return err
	}
	shipped := n.catalogue.Names()
	for _, feature := range slices.Clone(n.position.Known) {
		if slices.Contains(shipped, feature) {
			continue
		}
		if err := n.drop(ctx, feature); err != nil {
			return err
		}
	}
	for _, feature := range shipped {
		if slices.Contains(n.position.Known, feature) {
			continue
		}
		if err := n.prove(ctx, Entry{Feature: feature, Kind: Added}, Decision{}); err != nil {
			return err
		}
	}
	n.position.Catalogue, n.position.Known = n.catalogue.Version, shipped
	return nil
}

// drop switches a feature off wherever it is on.
func (n *session) drop(ctx context.Context, feature string) error {
	areas, err := n.book.AreasWith(ctx, feature)
	if err != nil {
		return err
	}
	for some := range slices.Chunk(areas, areasAtOnce) {
		if err := n.prove(ctx, Entry{Feature: feature, Kind: Deactivated, Areas: some}, Decision{}); err != nil {
			return err
		}
	}
	return nil
}
