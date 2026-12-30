// Tests of the order in which an object is deleted: number, proof, effect, event.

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
	made := []knowledge.Derivative{{ID: wire.NewID(), Kind: knowledge.FulltextIndex}}
	return made, p.note("derivatives", "derivatives")
}

func (p *parts) Delete(_ context.Context, deletion knowledge.Deletion) error {
	return p.note("records", fmt.Sprintf("effect %d by %d", deletion.Sequence, deletion.Evidence.Sequence))
}

func (p *parts) Write(_ context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	return wire.EvidenceRef{Sequence: 40}, p.note("chain", "proof "+entry.Type)
}

func (p *parts) Announce(_ context.Context, event string, _ map[string]any) error {
	return p.note("journal", "event "+event)
}

func TestTheProofComesBeforeTheEffect(t *testing.T) {
	all := []string{
		"number", "derivatives", "proof w.deletion", "effect 8 by 40", "event k09.original.deleted",
		"event k09.derivative.invalidated",
	}
	for missing, done := range map[string]int{
		"": 6, "number": 0, "derivatives": 1, "chain": 2, "records": 3, "journal": 4,
	} {
		given := &parts{missing: missing}
		service := deletion.Service{Records: given, Chain: given, Journal: given}
		object := wire.NewID()
		deleted, err := service.Delete(t.Context(), object, knowledge.Erasure, wire.NewID())
		if (missing == "") != (err == nil) || !slices.Equal(given.notes, all[:done]) {
			t.Errorf("without %q: %v, %v", missing, given.notes, err)
		}
		if err == nil && (deleted.Object != object || deleted.Sequence != 8 || deleted.Evidence.Sequence != 40) {
			t.Errorf("deletion %+v", deleted)
		}
	}
}
