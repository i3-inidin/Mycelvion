// Tests of the order in which statements change: proof, effect, events.

package statement_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/statement"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// errMissing is what a part answers that is not there.
var errMissing = errors.New("is not there")

// parts stands for everything a change needs and notes what happens. The part named in missing fails.
type parts struct {
	missing string
	notes   []string
	entries []evidence.Entry
	events  []map[string]any
}

// note notes a step, or fails.
func (p *parts) note(part, step string) error {
	if p.missing == part {
		return errMissing
	}
	p.notes = append(p.notes, step)
	return nil
}

func (p *parts) WriteAll(_ context.Context, entries []evidence.Entry) ([]wire.EvidenceRef, error) {
	places := make([]wire.EvidenceRef, len(entries))
	for index := range places {
		places[index].Sequence = uint64(len(p.entries) + index + 1)
	}
	p.entries = append(p.entries, entries...)
	return places, p.note("chain", fmt.Sprintf("proof of %d", len(entries)))
}

func (p *parts) SaveStatements(_ context.Context, statements ...knowledge.Statement) error {
	first, last := statements[0].Evidence.Sequence, statements[len(statements)-1].Evidence.Sequence
	return p.note("records", fmt.Sprintf("effect by %d to %d", first, last))
}

func (p *parts) Order(_ context.Context, work knowledge.Work, _ wire.ID, revision int) error {
	return p.note("work", fmt.Sprintf("%s %d", work, revision))
}

func (p *parts) Withdraw(_ context.Context, statements []wire.ID) error {
	return p.note("removal", fmt.Sprintf("withdraw %d", len(statements)))
}

func (p *parts) Announce(_ context.Context, event string, data map[string]any) error {
	p.events = append(p.events, data)
	return p.note("journal", event)
}

// step returns a change of a new statement of a person.
func step(change statement.Change, status knowledge.Status) statement.Step {
	return statement.Step{Change: change, Statement: knowledge.Statement{
		ID: wire.NewID(), Status: status, Owners: []wire.Pseudonym{"p-1"}, Hash: wire.SHA256([]byte("text")),
		Sources: []knowledge.Support{{Passage: "p", Object: "o", Revision: 2}},
	}}
}

func TestTheProofOfAChangeComesFirst(t *testing.T) {
	old := step(statement.Replaced, knowledge.Invalid)
	made := step(statement.Created, knowledge.Proposal)
	made.Replaces = old.Statement.ID
	all := []string{
		"proof of 2", "effect by 1 to 2", "publish 1", "withdraw 1", "k09.statement.changed", "k09.statement.changed",
	}
	for missing, done := range map[string]int{"": 6, "chain": 0, "records": 1, "work": 2, "removal": 3, "journal": 4} {
		given := &parts{missing: missing}
		service := statement.Service{Records: given, Chain: given, Journal: given}
		changed, err := service.Carry(t.Context(), made, old)
		if (missing == "") != (err == nil) || !slices.Equal(given.notes, all[:done]) {
			t.Errorf("without %q: %v, %v", missing, given.notes, err)
		}
		if missing != "" {
			continue
		}
		if len(changed) != 2 || changed[0].Evidence.Sequence != 1 || changed[1].Evidence.Sequence != 2 {
			t.Errorf("statements %+v", changed)
		}
		if given.events[0]["replaces"] != old.Statement.ID || given.events[1]["replaces"] != nil {
			t.Errorf("events %v", given.events)
		}
	}
}

func TestTheChainGetsNoMoreThanItTakes(t *testing.T) {
	given := &parts{}
	service := statement.Service{Records: given, Chain: given, Journal: given}
	steps := make([]statement.Step, 501)
	for index := range steps {
		steps[index] = step(statement.Invalidated, knowledge.Invalid)
	}
	changed, err := service.Carry(t.Context(), steps...)
	if err != nil || len(changed) != len(steps) || changed[500].Evidence.Sequence != 501 {
		t.Fatalf("%d statements, %v", len(changed), err)
	}
	expected := []string{
		"proof of 500", "effect by 1 to 500", "withdraw 500", "proof of 1", "effect by 501 to 501", "withdraw 1",
	}
	if !slices.Equal(given.notes[:6], expected) || len(given.events) != len(steps) {
		t.Errorf("%v and %d events", given.notes[:6], len(given.events))
	}
	reviewed := &parts{}
	service = statement.Service{Records: reviewed, Chain: reviewed, Journal: reviewed}
	if _, err := service.Carry(t.Context(), step(statement.Reviewed, knowledge.Reviewed)); err != nil {
		t.Fatal(err)
	}
	if len(reviewed.notes) != 3 {
		t.Errorf("a review changes something in the indexes: %v", reviewed.notes)
	}
	if none, err := service.Carry(t.Context()); err != nil || none != nil {
		t.Errorf("no change at all: %v, %v", none, err)
	}
}
