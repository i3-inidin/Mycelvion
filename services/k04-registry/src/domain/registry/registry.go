// Package registry has the rules of K04: what can be registered, who may change it, and what is hidden
// from whom (K04 LLD 2 and 3). It reads and writes nothing itself; Access, Records and Book do that.
package registry

import (
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Action is something K03 decides about.
type Action string

// The actions on entries (contract k03.policy-schema.v1).
const (
	Read   Action = "registry.read"
	Manage Action = "registry.manage"
)

// Person is who is behind a request, in the area for which they signed in.
type Person struct {
	ID   wire.Pseudonym
	Area wire.Area
}

// place returns the area in which a person uses a right: that of the entry, and for an entry of the
// installation, which belongs to every area, that of the person (K04 LLD 3).
func (p Person) place(entry Entry) wire.Area {
	if entry.Area == Installation {
		return p.Area
	}
	return entry.Area
}

// Access asks K03 what the person behind the call may do.
type Access interface {
	// Require returns nil when the person may do something with an entry in an area, otherwise a
	// Denial.
	Require(ctx context.Context, action Action, entry Entry, area wire.Area) error
	// Readable says for each entry whether the person may read it. The area is that of the person.
	Readable(ctx context.Context, entries []Entry, area wire.Area) ([]bool, error)
	// Purpose says whether the installation has a purpose, and whether agents may work for it.
	Purpose(ctx context.Context, id string) (known, agents bool, err error)
	// DataClasses returns the data classes of the installation.
	DataClasses(ctx context.Context) ([]string, error)
}

// Records are what is registered, for reading.
type Records interface {
	// Entry returns nil when there is no such entry.
	Entry(ctx context.Context, id wire.ID) (*Entry, error)
	// Entries returns the entries that a filter lets through, in the order of their registration.
	Entries(ctx context.Context, filter Filter) ([]Entry, error)
	// Version returns nil when the entry has no such version.
	Version(ctx context.Context, entry wire.ID, number Number) (*Version, error)
	// Versions returns the versions of an entry with lower numbers than the given one, newest first.
	Versions(ctx context.Context, entry wire.ID, below Number, limit int) ([]Version, error)
}

// Book is the registry inside of one change. Everything a change writes takes effect together, and only
// when it is in the evidence chain.
type Book interface {
	// Entry returns an entry that nobody else can change before this change has ended, or nil.
	Entry(ctx context.Context, id wire.ID) (*Entry, error)
	// SaveEntry keeps an entry, proves what happened to it and announces it.
	SaveEntry(ctx context.Context, happened Event, entry Entry) error
	// AddVersion keeps a version, proves it and announces it. The number of a version is used once.
	AddVersion(ctx context.Context, entry Entry, version Version) error
}

// Registry applies the rules.
type Registry struct {
	access  Access
	records Records
	kinds   []Kind
}

// New returns the registry of an installation that registers the given kinds.
func New(access Access, records Records, kinds []Kind) *Registry {
	return &Registry{access: access, records: records, kinds: kinds}
}

// enabled refuses a kind that the operator has not switched on.
func (r *Registry) enabled(kind Kind) error {
	if !slices.Contains(r.kinds, kind) {
		return refuse(KindNotEnabled, "this installation does not register the kind "+string(kind))
	}
	return nil
}

// readable returns nil when a person may read an entry. For everybody else it does not exist.
func (r *Registry) readable(ctx context.Context, by *Person, entry Entry) error {
	if by == nil {
		return nil
	}
	return hide(r.access.Require(ctx, Read, entry, by.place(entry)))
}

// allowed returns nil when a person may do something with an entry. Whoever may not even read it does
// not learn that it exists (K04 LLD 3.4).
func (r *Registry) allowed(ctx context.Context, by Person, action Action, entry Entry) error {
	err := r.access.Require(ctx, action, entry, by.place(entry))
	var denial *Denial
	if !errors.As(err, &denial) {
		return err
	}
	if hidden := r.readable(ctx, &by, entry); hidden != nil {
		return hidden
	}
	return err
}

// hide turns a denial into the answer about something that does not exist.
func hide(err error) error {
	var denial *Denial
	if errors.As(err, &denial) {
		return unknown()
	}
	return err
}
