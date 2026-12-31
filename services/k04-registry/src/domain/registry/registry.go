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
	Admit  Action = "registry.admit"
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
	Purpose(id string) (known, agents bool, err error)
	// DataClass says whether the installation has a data class.
	DataClass(id string) (known bool, err error)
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
	// Admission returns nil when there is no such admission.
	Admission(ctx context.Context, id wire.ID) (*Admission, error)
	// Admissions returns the admissions that a filter lets through, in the order in which somebody
	// asked for them.
	Admissions(ctx context.Context, filter AdmissionFilter) ([]Admission, error)
	// Matches returns the admissions that a question can be about: those in force, then the newest of
	// the others.
	Matches(ctx context.Context, asked Question) ([]Match, error)
	// Overdue returns admissions that are proposed or in force although their last day was before today.
	Overdue(ctx context.Context, today Day, limit int) ([]wire.ID, error)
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
	// Version returns nil when the entry has no such version.
	Version(ctx context.Context, entry wire.ID, number Number) (*Version, error)
	// Before returns the highest version below a number that has the same major and minor number, or
	// nil.
	Before(ctx context.Context, entry wire.ID, number Number) (*Version, error)
	// Admission returns an admission or nil. As long as this change goes on, nobody else can change it,
	// its entry or another admission of the entry.
	Admission(ctx context.Context, id wire.ID) (*Admission, error)
	// Open returns the admissions of an entry that are proposed or in force, in every area, in the order
	// of their requests.
	Open(ctx context.Context, entry wire.ID) ([]Admission, error)
	// SaveAdmission keeps an admission, proves what happened to it and announces it. It returns the
	// admission with its proof.
	SaveAdmission(ctx context.Context, happened Event, admission Admission) (Admission, error)
	// NamespaceTaken says whether an application besides an entry has a namespace and is in force in some
	// area. Nobody else can take the namespace before this change has ended.
	NamespaceTaken(ctx context.Context, namespace string, entry wire.ID) (bool, error)
	// AddRevalidation keeps that an incident has an admission tested again. It returns false when the
	// incident has done that before.
	AddRevalidation(ctx context.Context, admission, incident wire.ID) (bool, error)
	// SaveRevalidation keeps what K08 has found since an incident.
	SaveRevalidation(ctx context.Context, admission, incident wire.ID, found Retest) error
}

// Registry applies the rules.
type Registry struct {
	access  Access
	tests   Tests
	records Records
	kinds   []Kind
}

// New returns the registry of an installation that registers the given kinds.
func New(access Access, tests Tests, records Records, kinds []Kind) *Registry {
	return &Registry{access: access, tests: tests, records: records, kinds: kinds}
}

// enabled refuses a kind that the operator has not switched on.
func (r *Registry) enabled(kind Kind) error {
	if !slices.Contains(r.kinds, kind) {
		return refuse(KindNotEnabled, "this installation does not register the kind "+string(kind))
	}
	return nil
}

// readable returns nil when the person behind the call may read an entry in an area. For everybody else
// it does not exist.
func (r *Registry) readable(ctx context.Context, entry Entry, area wire.Area) error {
	return hide(r.access.Require(ctx, Read, entry, area))
}

// allowed returns nil when the person behind the call may do something with an entry in an area. Whoever
// may not even read it does not learn that it exists (K04 LLD 3.4).
func (r *Registry) allowed(ctx context.Context, action Action, entry Entry, area wire.Area) error {
	err := r.access.Require(ctx, action, entry, area)
	var denial *Denial
	if !errors.As(err, &denial) {
		return err
	}
	if hidden := r.readable(ctx, entry, area); hidden != nil {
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
