// Package ingest takes in what connectors deliver (K09 LLD 3.1 to 3.4): items with their rights, changed
// rights, deletions, and reports about the synchronisation. A connector delivers only for its own
// source. Nothing takes effect before its entry is in the evidence chain (I-03).
package ingest

import (
	"context"
	"errors"
	"log/slog"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records keeps the metadata. A search that finds nothing returns nil.
type Records interface {
	// Read runs work on one unchanging state, Write as one change.
	Read(ctx context.Context, work func(ctx context.Context) error) error
	Write(ctx context.Context, work func(ctx context.Context) error) error
	// Hold makes the current change the only one of an item until it ends.
	Hold(ctx context.Context, source wire.ID, name string) error

	Source(ctx context.Context, id wire.ID) (*knowledge.Source, error)
	SourceOf(ctx context.Context, connector string) (*knowledge.Source, error)
	Sync(ctx context.Context, source wire.ID) (knowledge.Sync, error)
	SaveSync(ctx context.Context, source wire.ID, sync knowledge.Sync) error

	// Held returns the next items of a source after an object.
	Held(ctx context.Context, source, after wire.ID, limit int) ([]knowledge.Held, error)
	Object(ctx context.Context, source wire.ID, name string) (*knowledge.Object, error)
	SaveObject(ctx context.Context, object knowledge.Object) error
	Revision(ctx context.Context, object wire.ID, number int) (*knowledge.Revision, error)
	SaveRevision(ctx context.Context, revision knowledge.Revision) error
	Rights(ctx context.Context, object wire.ID, version int) (*knowledge.Rights, error)
	SaveRights(ctx context.Context, object wire.ID, rights knowledge.Rights) error

	DeletionOf(ctx context.Context, source wire.ID, name string) (*knowledge.Deletion, error)
	// Erased reports whether this content of an item was erased here before.
	Erased(ctx context.Context, source wire.ID, name string, content wire.Hash) (bool, error)
	// Order adds work for a revision, and Backlog returns how much waits, up to a bound.
	Order(ctx context.Context, work knowledge.Work, object wire.ID, revision int) error
	Backlog(ctx context.Context, bound int) (int, error)
}

// Originals keeps the sealed contents.
type Originals interface {
	// Keep seals and stores the content of a new revision and completes the revision.
	Keep(ctx context.Context, area wire.Area, revision *knowledge.Revision, content []byte,
		described knowledge.Description) error
	// Describe replaces the description of a revision.
	Describe(ctx context.Context, revision *knowledge.Revision, described knowledge.Description) error
	Remove(ctx context.Context, place string) error
}

// Chain is the evidence chain.
type Chain interface {
	WriteAll(ctx context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error)
}

// Journal tells the other components about a change once it is in effect.
type Journal interface {
	Announce(ctx context.Context, event string, data map[string]any) error
}

// Classes has the current catalogues of K03.
type Classes interface {
	Catalogue() (*catalogue.Catalogue, error)
}

// People finds the pseudonyms of people by their subjects at an IDM. Those K02 does not know are
// missing in the answer.
type People interface {
	Resolve(ctx context.Context, idm string, subjects []string) (map[string]wire.Pseudonym, error)
}

// Deletions deletes objects.
type Deletions interface {
	Delete(
		ctx context.Context, objects []wire.ID, reason knowledge.Reason, request wire.ID,
	) ([]knowledge.Deletion, error)
}

// Service carries out what connectors deliver.
type Service struct {
	Records   Records
	Originals Originals
	Chain     Chain
	Journal   Journal
	Classes   Classes
	People    People
	Deletions Deletions
	Problems  *problem.Catalogue
	Log       *slog.Logger
	// Backlog is how much work may wait for the derivation before no new content is taken.
	Backlog int
}

// attempts is how often a delivery begins again because another change of the same item was faster.
const attempts = 3

// errOvertaken says that an item changed between the preparation of a change and the change.
var errOvertaken = errors.New("another change of the item was faster")

// repeat runs an attempt again while others are faster.
func (s *Service) repeat(attempt func() error) error {
	for range attempts {
		if err := attempt(); !errors.Is(err, errOvertaken) {
			return err
		}
	}
	return s.Problems.New("unavailable.overloaded", problem.WithCause(errOvertaken))
}

// source returns the source a connector delivers for. That another one names it is recorded.
func (s *Service) source(ctx context.Context, connector string, id wire.ID) (*knowledge.Source, error) {
	found, err := s.Records.Source(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case found == nil:
		return nil, s.Problems.New("invalid.not_found")
	case found.Connector != connector:
		return nil, s.Problems.New("forbidden.source")
	}
	return found, nil
}

// state is what the metadata say about an item.
type state struct {
	source *knowledge.Source
	// The others are nil when K09 does not have the item. Rights are also nil for an item of a mapped
	// source.
	object   *knowledge.Object
	revision *knowledge.Revision
	rights   *knowledge.Rights
}

// state reads what the metadata say about an item of a connector's source.
func (s *Service) state(ctx context.Context, connector string, source wire.ID, name string) (found state, err error) {
	if found.source, err = s.source(ctx, connector, source); err != nil {
		return found, err
	}
	if found.object, err = s.Records.Object(ctx, source, name); err != nil || found.object == nil {
		return found, err
	}
	if found.revision, err = s.Records.Revision(ctx, found.object.ID, found.object.Revision); err != nil {
		return found, err
	}
	if found.object.Rights > 0 {
		found.rights, err = s.Records.Rights(ctx, found.object.ID, found.object.Rights)
	}
	return found, err
}

// same reports whether nothing that counts has changed between two states.
func (s state) same(now state) bool {
	if s.source.Evidence != now.source.Evidence || (s.object == nil) != (now.object == nil) {
		return false
	}
	return s.object == nil || (s.object.ID == now.object.ID && s.object.Evidence == now.object.Evidence &&
		s.object.Rights == now.object.Rights)
}

// hold keeps other changes of an item away and returns its state now. It ends the attempt when another
// change was faster than the one that was prepared.
func (s *Service) hold(ctx context.Context, connector string, before state, name string) (state, error) {
	if err := s.Records.Hold(ctx, before.source.ID, name); err != nil {
		return state{}, err
	}
	now, err := s.state(ctx, connector, before.source.ID, name)
	if err == nil && !before.same(now) {
		err = errOvertaken
	}
	return now, err
}

// invalid refuses a delivery and says what does not fit.
func (s *Service) invalid(detail string) error {
	return s.Problems.New("invalid.request", problem.WithDetail(detail))
}
