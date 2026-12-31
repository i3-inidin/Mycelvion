// Package statement carries out changes of statements (K09 LLD 2.2): the proof first, then the effect with
// the work that brings the indexes up to it, then the event. Both units of K09 do it in the same way,
// because a statement ends with a source of it, whoever deletes that one.
package statement

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// kind is the evidence type of every change.
	kind = "k09.statement"
	// changed is the event about every change.
	changed = "k09.statement.changed"
	// share is how many entries the evidence chain takes at once.
	share = 500
)

// Change is what happens to a statement, as the evidence chain names it.
type Change string

// The changes of a statement.
const (
	Created  Change = "created"
	Reviewed Change = "reviewed"
	// Rejected, Replaced and Invalidated end it. The last one comes with the deletion of a source.
	Rejected    Change = "rejected"
	Replaced    Change = "replaced"
	Invalidated Change = "invalidated"
)

// Step is one change.
type Step struct {
	Change Change
	// Statement is as it is after the change, only its evidence is still missing.
	Statement knowledge.Statement
	// Replaces is the statement whose place it takes with this change, or empty.
	Replaces wire.ID
}

// Records keeps the statements.
type Records interface {
	// SaveStatements adds statements, or changes the status and the review of those that exist.
	SaveStatements(ctx context.Context, statements ...knowledge.Statement) error
	// Order adds work for a statement, and Withdraw orders that several leave the indexes.
	Order(ctx context.Context, work knowledge.Work, statement wire.ID, revision int) error
	Withdraw(ctx context.Context, statements []wire.ID) error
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

// Service carries out changes. Whoever calls it has checked them, and gives them a transaction in which
// nobody else changes the statements.
type Service struct {
	Records Records
	Chain   Chain
	Journal Journal
}

// entry has the fields of the evidence type.
type entry struct {
	Statement wire.ID          `json:"statement"`
	Change    Change           `json:"change"`
	Status    knowledge.Status `json:"status"`
	Origin    string           `json:"origin"`
	Text      wire.Hash        `json:"text_hash"`
	Sources   []string         `json:"sources"`
}

// Carry carries out changes as a part of the current one, and returns the statements with the entries
// about them.
func (s *Service) Carry(ctx context.Context, steps ...Step) ([]knowledge.Statement, error) {
	var all []knowledge.Statement
	for some := range slices.Chunk(steps, share) {
		entries, statements := make([]evidence.Entry, len(some)), make([]knowledge.Statement, len(some))
		for index := range some {
			entries[index] = some[index].entry()
		}
		places, err := s.Chain.WriteAll(ctx, entries)
		if err != nil {
			return nil, err
		}
		for index, each := range some {
			statements[index] = each.Statement
			statements[index].Evidence = places[index]
		}
		if err := s.Records.SaveStatements(ctx, statements...); err != nil {
			return nil, err
		}
		if err := s.order(ctx, some); err != nil {
			return nil, err
		}
		all = append(all, statements...)
	}
	for index := range all {
		if err := s.Journal.Announce(ctx, changed, event(steps[index], &all[index])); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// order orders the work that changes leave: a new statement goes into the indexes, and one that has ended
// leaves them. A review changes nothing there, because the metadata say what a statement is worth.
func (s *Service) order(ctx context.Context, steps []Step) error {
	var ended []wire.ID
	for _, each := range steps {
		if !each.Statement.Status.InForce() {
			ended = append(ended, each.Statement.ID)
			continue
		}
		if each.Change != Created {
			continue
		}
		if err := s.Records.Order(ctx, knowledge.Publish, each.Statement.ID, 1); err != nil {
			return err
		}
	}
	if len(ended) == 0 {
		return nil
	}
	return s.Records.Withdraw(ctx, ended)
}

// entry returns the entry about a change. It names the passages that the statement rests on, but not what
// they or the statement say.
func (s *Step) entry() evidence.Entry {
	made := entry{
		Statement: s.Statement.ID, Change: s.Change, Status: s.Statement.Status, Origin: s.Statement.Origin(),
		Text: s.Statement.Hash,
	}
	for _, source := range s.Statement.Sources {
		made.Sources = append(made.Sources, source.Ref())
	}
	return evidence.Entry{Type: kind, Fields: made}
}

// event returns what the other components learn about a change.
func event(step Step, statement *knowledge.Statement) map[string]any {
	data := map[string]any{
		"statement": statement.ID, "status": statement.Status, "owners": statement.Owners,
		"evidence": statement.Evidence,
	}
	if step.Replaces != "" {
		data["replaces"] = step.Replaces
	}
	return data
}
