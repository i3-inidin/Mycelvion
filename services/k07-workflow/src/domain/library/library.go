// Package library has the definitions of workflows that K04 keeps: people register them there, and see which
// ones they may start (K07 LLD 2.1 and 3).
package library

import (
	"context"
	"errors"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
)

// Person is who asks, in the area of their token.
type Person struct {
	ID   wire.Pseudonym
	Area wire.Area
}

// State is that of the admission of a version. K04 has more of them than those that K07 looks at.
type State string

// The states of a version that somebody can start, or will be able to start when a second person agrees.
const (
	Proposed State = "proposed"
	Admitted State = "admitted"
)

// Entry is a workflow in K04.
type Entry struct {
	ID    wire.ID        `json:"id"`
	Name  string         `json:"subject"`
	Owner wire.Pseudonym `json:"owner"`
}

// NewEntry is a workflow that K04 does not know yet. Its owner also answers for it.
type NewEntry struct {
	Name    string
	Area    wire.Area
	Owner   wire.Pseudonym
	Purpose string
	Risk    string
}

// Admission says what K04 has decided about a version.
type Admission struct {
	State   State     `json:"state"`
	Entry   wire.ID   `json:"entry"`
	Version string    `json:"version"`
	Hash    wire.Hash `json:"manifest_hash"`
}

// Info is what people learn about a definition (DefinitionInfo in the contract).
type Info struct {
	Name        string                      `json:"name"`
	Version     string                      `json:"version"`
	Description string                      `json:"description,omitzero"`
	Purpose     string                      `json:"purpose"`
	Inputs      map[string]definition.Field `json:"inputs,omitzero"`
	Entry       wire.ID                     `json:"registry_entry"`
	State       State                       `json:"state"`
}

// ErrExists says that K04 has a version with this number already.
var ErrExists = errors.New("the entry has this version already")

// Registry is K04. What changes something there, and Find, happens with the rights of the person behind the
// call; the rest K07 asks on its own account.
type Registry interface {
	// Find returns the active entry of a name in an area, or nil when the person sees none.
	Find(ctx context.Context, area wire.Area, name string) (*Entry, error)
	// Register adds an entry. The same key returns the same entry.
	Register(ctx context.Context, key string, wanted NewEntry) (Entry, error)
	// Publish adds a version, or returns ErrExists.
	Publish(ctx context.Context, key string, entry wire.ID, made *definition.Definition) error
	// Propose asks for the admission of a version in an area.
	Propose(ctx context.Context, key string, entry wire.ID, version string, area wire.Area) error

	// Entries returns the active entries of an area.
	Entries(ctx context.Context, area wire.Area) ([]Entry, error)
	// Admission returns what K04 has decided about a version, or without one about the one in force.
	Admission(ctx context.Context, area wire.Area, name, version string) (Admission, error)
	// Manifest returns the definition that is in a version.
	Manifest(ctx context.Context, entry wire.ID, version string) (Manifest, error)
}

// Rights is K03.
type Rights interface {
	// MayStart returns those of the entries of an area that the person behind the call may start.
	MayStart(ctx context.Context, area wire.Area, entries []Entry) ([]Entry, error)
}

// Catalogues are the purposes and data classes of the installation.
type Catalogues interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// Library registers and offers definitions.
type Library struct {
	registry   Registry
	rights     Rights
	catalogues Catalogues
	log        *slog.Logger
	shelf      shelf
}

// New returns the library of the installation.
func New(registry Registry, rights Rights, catalogues Catalogues, log *slog.Logger) *Library {
	return &Library{registry: registry, rights: rights, catalogues: catalogues, log: log}
}

// about returns what people learn about a definition.
func about(made *definition.Definition, entry wire.ID, state State) Info {
	return Info{
		Name: made.Name, Version: made.Version, Description: made.Description, Purpose: made.Purpose,
		Inputs: made.Inputs, Entry: entry, State: state,
	}
}
