// Package administration sets up the sources and knowledge spaces of an area (K09 LLD 2.3 and 2.4) and looks
// after its indexes (3.1).
// Whoever calls it has asked for the right of the person before, and gives every change a transaction.
package administration

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records keeps sources and knowledge spaces. A search that finds nothing returns nil.
type Records interface {
	// Administer makes the current change the only one of sources and spaces until it ends.
	Administer(ctx context.Context) error
	Space(ctx context.Context, area wire.Area, id string) (*knowledge.Space, error)
	SaveSpace(ctx context.Context, space knowledge.Space) error
	Source(ctx context.Context, id wire.ID) (*knowledge.Source, error)
	SourceNamed(ctx context.Context, area wire.Area, name string) (*knowledge.Source, error)
	SourceOf(ctx context.Context, connector string) (*knowledge.Source, error)
	SaveSource(ctx context.Context, source knowledge.Source) error
	// Sync returns what the connector of a source reported last.
	Sync(ctx context.Context, source wire.ID) (knowledge.Sync, error)

	Read(ctx context.Context, work func(ctx context.Context) error) error
	// Partition returns the indexes that an area uses.
	Partition(ctx context.Context, area wire.Area) (knowledge.Partition, error)
	PendingOf(ctx context.Context, area wire.Area) (map[knowledge.Work]knowledge.Pending, error)
	GivenUp(ctx context.Context, area wire.Area) ([]knowledge.GivenUp, error)
	// Repeat orders work again that was given up, and returns how much it was.
	Repeat(ctx context.Context, area wire.Area, which knowledge.WorkSelection) (int, error)
}

// Chain is the evidence chain.
type Chain interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Journal tells the other components about a change once it is in effect.
type Journal interface {
	Announce(ctx context.Context, event string, data map[string]any) error
}

// Classes has the current catalogues of K03.
type Classes interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// Service carries out changes of sources and knowledge spaces.
type Service struct {
	Records  Records
	Chain    Chain
	Journal  Journal
	Classes  Classes
	Problems *problem.Catalogue
}

// spaceEntry has the fields of the evidence type k09.space.
type spaceEntry struct {
	Space     string    `json:"space"`
	Change    string    `json:"change"`
	DataClass string    `json:"data_class"`
	Groups    wire.Hash `json:"groups_hash"`
}

// ConfigureSpace creates a knowledge space or replaces what is known about it. The same space again
// changes nothing.
func (s *Service) ConfigureSpace(ctx context.Context, space knowledge.Space) (*knowledge.Space, error) {
	classes, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	class, known := classes.Class(space.DataClass)
	if !known || class.LiveCheck == catalogue.LiveOnly {
		return nil, s.Problems.New("invalid.data_class",
			problem.WithDetail("data_class: nothing of the class "+space.DataClass+" can be kept"))
	}
	before, err := s.Records.Space(ctx, space.Area, space.ID)
	if err != nil {
		return nil, err
	}
	change := "created"
	if before != nil {
		change, space.Evidence = "changed", before.Evidence
		if same(*before, space) {
			return before, nil
		}
	}
	groups, err := hashOf(map[string][]string{"writers": space.Writers, "readers": space.Readers})
	if err != nil {
		return nil, err
	}
	space.Evidence, err = s.Chain.Write(ctx, evidence.Entry{Type: "k09.space", Fields: spaceEntry{
		string(space.Area) + "/" + space.ID, change, space.DataClass, groups,
	}})
	if err != nil {
		return nil, err
	}
	return &space, s.Records.SaveSpace(ctx, space)
}

// hashOf returns the hash of the canonical JSON form of a value.
func hashOf(value any) (wire.Hash, error) {
	text, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("hash of a configuration: %w", err)
	}
	canonical, err := wire.CanonicalJSON(text)
	if err != nil {
		return "", fmt.Errorf("hash of a configuration: %w", err)
	}
	return wire.SHA256(canonical), nil
}

// same reports whether two configurations say the same, whatever way they are written.
func same(one, other any) bool {
	first, err := hashOf(one)
	if err != nil {
		return false
	}
	second, err := hashOf(other)
	return err == nil && first == second
}
