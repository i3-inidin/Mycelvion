// Package deletion deletes objects (K09 LLD 3.4), whoever wants it: their source, K17, or the replay
// after a restore. Both units of K09 do it in the same way.
package deletion

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Records keeps the deletions.
type Records interface {
	// LastDeletion returns the number of the last deletion and makes the current change the only one
	// that adds one.
	LastDeletion(ctx context.Context) (int64, error)
	Delete(ctx context.Context, deletion knowledge.Deletion) error
}

// Chain is the evidence chain.
type Chain interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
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
	Original wire.ID          `json:"original"`
	Reason   knowledge.Reason `json:"reason"`
	Request  wire.ID          `json:"request,omitzero"`
	Sequence int64            `json:"deletion_sequence"`
}

// Delete deletes an object that is there, as a part of the current change. Request is the request K17
// decided about, or empty. Nobody finds the object once the change has ended.
func (s *Service) Delete(
	ctx context.Context, object wire.ID, reason knowledge.Reason, request wire.ID,
) (*knowledge.Deletion, error) {
	last, err := s.Records.LastDeletion(ctx)
	if err != nil {
		return nil, err
	}
	deletion := &knowledge.Deletion{
		Sequence: last + 1, Object: object, Reason: reason, Request: request, Time: wire.Now().Time,
	}
	deletion.Evidence, err = s.Chain.Write(ctx, evidence.Entry{
		Type: "w.deletion", Fields: entry{object, reason, request, deletion.Sequence},
	})
	if err != nil {
		return nil, err
	}
	if err := s.Records.Delete(ctx, *deletion); err != nil {
		return nil, err
	}
	return deletion, s.Journal.Announce(ctx, "k09.original.deleted", map[string]any{
		"object": object, "deletion_sequence": deletion.Sequence, "reason": reason, "evidence": deletion.Evidence,
	})
}
