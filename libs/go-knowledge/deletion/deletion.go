// Package deletion deletes objects (K09 LLD 3.4), whoever wants it: their source, K17, or the replay
// after a restore. Both units of K09 do it in the same way.
package deletion

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/statement"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// kind is the evidence type of a deletion.
const kind = "w.deletion"

// Records keeps the deletions.
type Records interface {
	// LastDeletion returns the number of the last deletion and makes the current change the only one
	// that adds one.
	LastDeletion(ctx context.Context) (int64, error)
	// Derivatives returns what was made from an object and is valid until its deletion.
	Derivatives(ctx context.Context, object wire.ID) ([]knowledge.Derivative, error)
	Delete(ctx context.Context, deletions ...knowledge.Deletion) error
	// RestingOn returns the statements in force that name one of these objects as a source, and makes the
	// current change the only one of them.
	RestingOn(ctx context.Context, objects []wire.ID) ([]knowledge.Statement, error)

	statement.Records
}

// Chain is the evidence chain.
type Chain interface {
	// WriteAll writes all entries or none.
	WriteAll(ctx context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error)
}

// Journal tells the other components about a change once it is in effect.
type Journal interface {
	Announce(ctx context.Context, event string, data map[string]any) error
}

// Service deletes objects.
type Service struct {
	Records Records
	Chain   Chain
	Journal Journal
}

// entry has the fields of the evidence type w.deletion.
type entry struct {
	Original    wire.ID          `json:"original"`
	Derivatives []wire.ID        `json:"derivatives,omitempty"`
	Reason      knowledge.Reason `json:"reason"`
	Request     wire.ID          `json:"request,omitzero"`
	Decision    string           `json:"decision,omitempty"`
	Sequence    int64            `json:"deletion_sequence"`
}

// Delete deletes objects that are there, all or none, as a part of the current change. There can be as
// many as the evidence chain takes at once. Once the change has ended, nobody finds the objects, and what was
// made from them is invalid. A statement that rests on one of them has an entry and an event of its own,
// because its owners have to know.
func (s *Service) Delete(
	ctx context.Context, objects []wire.ID, cause knowledge.Cause,
) ([]knowledge.Deletion, error) {
	last, err := s.Records.LastDeletion(ctx)
	if err != nil {
		return nil, err
	}
	count, now := len(objects), wire.Now().Time
	deletions, made := make([]knowledge.Deletion, count), make([][]knowledge.Derivative, count)
	entries, decision := make([]evidence.Entry, count), ""
	if cause.Decision != (wire.EvidenceRef{}) {
		decision = cause.Decision.Form()
	}
	for index, object := range objects {
		if made[index], err = s.Records.Derivatives(ctx, object); err != nil {
			return nil, err
		}
		all, statements := named(made[index])
		number := last + int64(index) + 1
		deletions[index] = knowledge.Deletion{
			Sequence: number, Object: object, Reason: cause.Reason, Request: cause.Request, Decision: cause.Decision,
			Time: now, Statements: statements,
		}
		entries[index] = evidence.Entry{
			Type: kind, Fields: entry{object, all, cause.Reason, cause.Request, decision, number},
		}
	}
	places, err := s.Chain.WriteAll(ctx, entries)
	if err != nil {
		return nil, err
	}
	for index, place := range places {
		deletions[index].Evidence = place
	}
	return deletions, s.apply(ctx, deletions, made)
}

// apply brings deletions into effect that have their proof, and tells the others about them and about
// everything that was made from their objects.
func (s *Service) apply(ctx context.Context, deletions []knowledge.Deletion, made [][]knowledge.Derivative) error {
	objects := make([]wire.ID, len(deletions))
	for index, deletion := range deletions {
		objects[index] = deletion.Object
	}
	// Somebody can review one of the statements at this moment, and waits for nothing that is held here.
	ended, err := s.Records.RestingOn(ctx, objects)
	if err != nil {
		return err
	}
	if err := s.Records.Delete(ctx, deletions...); err != nil {
		return err
	}
	for index, deletion := range deletions {
		if err := announce(ctx, s.Journal, deletion, made[index]); err != nil {
			return err
		}
	}
	steps := make([]statement.Step, len(ended))
	for index, each := range ended {
		each.Status = knowledge.Invalid
		steps[index] = statement.Step{Change: statement.Invalidated, Statement: each}
	}
	changes := statement.Service{Records: s.Records, Chain: s.Chain, Journal: s.Journal}
	_, err = changes.Carry(ctx, steps...)
	return err
}

// named returns the IDs of derivatives, and those of the statements among them.
func named(made []knowledge.Derivative) (all, statements []wire.ID) {
	for _, each := range made {
		all = append(all, each.ID)
		if each.Kind == knowledge.KnowledgeStatement {
			statements = append(statements, each.ID)
		}
	}
	return all, statements
}

// announce tells the others which object is deleted, and what is invalid with it.
func announce(
	ctx context.Context, journal Journal, deletion knowledge.Deletion, made []knowledge.Derivative,
) error {
	err := journal.Announce(ctx, "k09.original.deleted", map[string]any{
		"object": deletion.Object, "deletion_sequence": deletion.Sequence, "reason": deletion.Reason,
		"evidence": deletion.Evidence,
	})
	for _, derivative := range made {
		if err != nil {
			break
		}
		err = journal.Announce(ctx, "k09.derivative.invalidated", map[string]any{
			"derivative": derivative.ID, "kind": derivative.Kind, "cause": deletion.Object,
			"evidence": deletion.Evidence,
		})
	}
	return err
}
