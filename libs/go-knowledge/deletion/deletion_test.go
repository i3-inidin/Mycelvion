// Tests of the order in which objects are deleted: numbers, proof, effect, events.

package deletion_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// errMissing is what a part answers that is not there.
var errMissing = errors.New("is not there")

// parts stands for everything a deletion needs and notes what happens. The part named in missing fails.
type parts struct {
	missing string
	notes   []string
}

// note notes a step, or fails.
func (p *parts) note(part, step string) error {
	if p.missing == part {
		return errMissing
	}
	p.notes = append(p.notes, step)
	return nil
}

func (p *parts) LastDeletion(context.Context) (int64, error) { return 7, p.note("number", "number") }

func (p *parts) Derivatives(context.Context, wire.ID) ([]knowledge.Derivative, error) {
	made := []knowledge.Derivative{{ID: wire.NewID(), Kind: knowledge.KnowledgeStatement}}
	return made, p.note("derivatives", "derivatives")
}

func (p *parts) Delete(_ context.Context, deletions ...knowledge.Deletion) error {
	step := "effect"
	for _, each := range deletions {
		step += fmt.Sprintf(" %d by %d", each.Sequence, each.Evidence.Sequence)
	}
	return p.note("records", step)
}

func (p *parts) RestingOn(_ context.Context, objects []wire.ID) ([]knowledge.Statement, error) {
	return []knowledge.Statement{{ID: wire.NewID(), Status: knowledge.Reviewed}},
		p.note("statements", fmt.Sprintf("statements on %d", len(objects)))
}

func (p *parts) SaveStatements(_ context.Context, statements ...knowledge.Statement) error {
	return p.note("ended", fmt.Sprintf("%d %s", len(statements), statements[0].Status))
}

func (p *parts) Order(context.Context, knowledge.Work, wire.ID, int) error {
	return p.note("work", "order")
}

func (p *parts) Withdraw(_ context.Context, statements []wire.ID) error {
	return p.note("work", fmt.Sprintf("withdraw %d", len(statements)))
}

func (p *parts) WriteAll(_ context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error) {
	places, next := make([]wire.EvidenceRef, len(entries)), uint64(40)
	for index := range places {
		places[index].Sequence = next
		next++
	}
	return places, p.note("chain", fmt.Sprintf("proof of %d %s", len(entries), entries[0].Type))
}

func (p *parts) Announce(_ context.Context, event string, _ map[string]any) error {
	return p.note("journal", "event "+event)
}

func TestTheProofComesBeforeTheEffect(t *testing.T) {
	all := []string{
		"number", "derivatives", "derivatives", "proof of 2 w.deletion", "statements on 2", "effect 8 by 40 9 by 41",
		"event k09.original.deleted", "event k09.derivative.invalidated",
		"event k09.original.deleted", "event k09.derivative.invalidated",
		"proof of 1 k09.statement", "1 invalid", "withdraw 1", "event k09.statement.changed",
	}
	for missing, done := range map[string]int{
		"": 14, "number": 0, "derivatives": 1, "chain": 3, "statements": 4, "records": 5, "journal": 6, "ended": 11,
		"work": 12,
	} {
		given := &parts{missing: missing}
		service := deletion.Service{Records: given, Chain: given, Journal: given}
		objects := []wire.ID{wire.NewID(), wire.NewID()}
		deleted, err := service.Delete(t.Context(), objects, knowledge.Cause{Reason: knowledge.Erasure})
		if (missing == "") != (err == nil) || !slices.Equal(given.notes, all[:done]) {
			t.Errorf("without %q: %v, %v", missing, given.notes, err)
		}
		for index, each := range deleted {
			if each.Object != objects[index] || each.Sequence != int64(index)+8 || len(each.Statements) != 1 {
				t.Errorf("deletion %+v", each)
			}
		}
	}
}
