// Package journal tells the other components what has happened to budgets, and proves in the evidence
// chain that one is exhausted (K16 LLD 3.4). Events and entries wait in the outbox of the unit's
// database, so that they cannot come apart from the change, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// The kinds of messages in the outbox. They do not wait for each other.
const (
	entryKind = "entry"
	eventKind = "event"
)

// budgetEntry is the evidence type of everything that happens to a budget.
const budgetEntry = "k16.budget"

// Journal writes entries and events into the outbox and sends them. It implements postgres.Journal.
type Journal struct {
	chain   *evidence.Writer
	bus     *events.Bus
	entries *outbox.Relay
	events  *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{chain: chain, bus: bus}
	made.entries = outbox.NewStep(database, log, entryKind, made.prove)
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits
// because K13 or the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("evidence of budgets", j.entries.Waiting)
	base.Health.AddNotice("events of budgets", j.events.Waiting)
	base.Go("evidence of budgets", j.entries.Run)
	base.Go("events of budgets", j.events.Run)
}

// Reached tells that a percentage of a budget is used.
func (j *Journal) Reached(ctx context.Context, tx pgx.Tx, budget budgets.Budget, starts time.Time, percent int) error {
	return j.tell(ctx, tx, "k16.budget.threshold", map[string]any{
		"budget": budget.ID, "scope": budget.Scope, "subject": budget.Subject, "percent": percent,
		"period_start": wire.At(starts),
	})
}

// Exhausted proves that a budget refuses in a period. Everybody else hears of it unless the budget is
// for people: every consumer gets every event, and what a person used concerns only that person.
func (j *Journal) Exhausted(ctx context.Context, tx pgx.Tx, budget budgets.Budget, starts time.Time) error {
	if err := j.put(ctx, tx, budget, "exhausted"); err != nil || budget.Scope == budgets.User {
		return err
	}
	return j.tell(ctx, tx, "k16.budget.exhausted", map[string]any{
		"budget": budget.ID, "scope": budget.Scope, "subject": budget.Subject, "period_start": wire.At(starts),
	})
}

// Deleted proves that a budget is gone with the person it was for. An administrator who deletes one is
// proven before the change; here K17 has the proof of what the person wanted.
func (j *Journal) Deleted(ctx context.Context, tx pgx.Tx, budget budgets.Budget) error {
	return j.put(ctx, tx, budget, "deleted")
}

// Began tells that a period has begun.
func (j *Journal) Began(ctx context.Context, tx pgx.Tx, length periods.Length, starts time.Time) error {
	return j.tell(ctx, tx, "k16.period.reset", map[string]any{"period": length, "period_start": wire.At(starts)})
}

// tell adds an event to the transaction of its change. One that does not match the contract is an
// error here and undoes the change, because later it would only hold up all others.
func (j *Journal) tell(ctx context.Context, tx pgx.Tx, kind string, data map[string]any) error {
	id := wire.NewID()
	event, err := j.bus.New(id, kind, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: id, Kind: eventKind, Content: content})
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}

// waiting is an entry in the outbox, with the run it belongs to.
type waiting struct {
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2).
	Version int            `json:"version"`
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Trace   callctx.Trace  `json:"trace"`
	Fields  jsontext.Value `json:"fields"`
}

// put adds an entry about a budget to the transaction of its change, checked for the same reason.
func (j *Journal) put(ctx context.Context, tx pgx.Tx, budget budgets.Budget, change string) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return errors.New("an entry about a budget belongs to a run")
	}
	written, version, err := fields(budget, change)
	if err != nil {
		return err
	}
	content, err := json.Marshal(waiting{
		Version: version, Purpose: call.Purpose, Run: call.Run, Trace: call.Trace, Fields: written,
	})
	if err != nil {
		return fmt.Errorf("entry about a budget: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// fields returns the checked fields of an entry about a budget, and the version of the type that they fit.
func fields(budget budgets.Budget, change string) (written jsontext.Value, version int, err error) {
	written, err = json.Marshal(budget.Proof(change), json.Deterministic(true))
	if err != nil {
		return nil, 0, fmt.Errorf("fields of %s: %w", budgetEntry, err)
	}
	declared, known := evidence.Types.EvidenceType(budgetEntry)
	if !known {
		return nil, 0, fmt.Errorf("there is no evidence type %s", budgetEntry)
	}
	if err := declared.CheckFields(written); err != nil {
		return nil, 0, fmt.Errorf("fields of %s: %w", budgetEntry, err)
	}
	return written, declared.Version, nil
}

// prove writes an entry into the evidence chain, on K16's own account. The identifier of the message
// is the key of the entry, so a repeat is no second entry.
func (j *Journal) prove(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	ctx, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	_, err := j.chain.Write(ctx, evidence.Entry{
		Type: budgetEntry, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
	})
	return err
}
