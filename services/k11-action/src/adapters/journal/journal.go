// Package journal tells other components what happens to declarations and referrals (contract
// k11.events.v1), and proves in the evidence chain what ends without a call. Events and entries wait in the
// outbox of the unit's database, so they cannot come apart from the change, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

// The kinds of messages in the outbox. They do not wait for each other: K01 hears of a referral also while
// K13 takes nothing.
const (
	eventKind = "event"
	entryKind = "entry"
)

// The events of k11.events.v1 about declarations.
const (
	referralChanged = "k11.referral.changed"
	contentRejected = "k11.content.rejected"
)

// The evidence types of what ends without a call.
const (
	attemptEnded     = "t.step"
	referralAnswered = "h.approval"
)

// Bus makes events of the unit's contract and publishes them; events.Bus does.
type Bus interface {
	New(id wire.ID, kind string, data any) (events.Event, error)
	Publish(ctx context.Context, event events.Event) error
}

// Chain writes into the evidence chain; evidence.Writer does.
type Chain interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Note keeps the entry that proves the end of an attempt; postgres.NoteEnd does.
type Note func(ctx context.Context, tx pgx.Tx, at declaration.Attempt, entry wire.EvidenceRef) error

// Journal writes events and entries into the outbox and sends them. It implements postgres.Journal.
type Journal struct {
	bus     Bus
	chain   Chain
	note    Note
	events  *outbox.Relay
	entries *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain Chain, bus Bus, note Note, log *slog.Logger) *Journal {
	made := &Journal{bus: bus, chain: chain, note: note}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	made.entries = outbox.NewStep(database, log, entryKind, made.write)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// the event transport or K13 does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of actions", j.events.Waiting)
	base.Health.AddNotice("evidence of actions", j.entries.Waiting)
	base.Go("events of actions", j.events.Run)
	base.Go("evidence of actions", j.entries.Run)
}

// Changed says that a referral waits for a person, or what has become of it.
func (j *Journal) Changed(ctx context.Context, tx pgx.Tx, about referral.Referral) error {
	return j.tell(ctx, tx, referralChanged, map[string]any{
		"referral": about.ID, "declaration": about.Declaration, "run": about.Run, "area": about.Bound.Area,
		"action": about.Bound.Action, "state": about.State, "expires": wire.At(about.Expires),
	})
}

// Refused says that rules have denied an action of an agent. The event is there to find agents that somebody
// else steers, so what a person does without an agent has none.
func (j *Journal) Refused(ctx context.Context, tx pgx.Tx, denied declaration.Declaration) error {
	if !denied.Acting.IsAgent() {
		return nil
	}
	return j.tell(ctx, tx, contentRejected, map[string]any{
		"declaration": denied.ID, "agent": denied.Acting, "action": denied.Action, "rules": denied.Decision.Rules,
		"stage": "decision", "evidence": denied.Decision.Evidence,
	})
}

// Undecided proves that a referral has ended without a decision.
func (j *Journal) Undecided(ctx context.Context, tx pgx.Tx, about referral.Referral) error {
	return j.prove(ctx, tx, waiting{Type: referralAnswered, Purpose: about.Bound.Purpose, Run: about.Run},
		map[string]any{"referral": about.ID, "declaration": about.Declaration, "result": about.State})
}

// Ended proves how the attempt of a declaration has ended.
func (j *Journal) Ended(
	ctx context.Context, tx pgx.Tx, last declaration.Declaration, ended declaration.End,
) error {
	at := attempt(last.Attempt)
	return j.prove(ctx, tx, waiting{Type: attemptEnded, Purpose: last.Purpose, Run: last.Run, Ends: &at},
		map[string]any{
			"plan": at.Plan, "step": at.Step, "attempt": at.Number, "jti": last.StepToken,
			"result": ended.Result, "reason": ended.Reason,
		})
}

// tell adds an event to the transaction of its change. One that does not match the contract is an error here
// and undoes the change, because later it would only hold up all others.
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
	Type    string         `json:"type"`
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Fields  jsontext.Value `json:"fields"`
	// Ends is the attempt whose end the entry proves, if it proves one.
	Ends *attempt `json:"ends,omitzero"`
}

// attempt is a declaration.Attempt with the names of its members in the outbox.
type attempt struct {
	Plan   wire.ID `json:"plan"`
	Step   int     `json:"step"`
	Number int     `json:"number"`
}

// prove adds an entry to the transaction of its change, checked for the same reason as an event.
func (j *Journal) prove(ctx context.Context, tx pgx.Tx, entry waiting, said map[string]any) (err error) {
	if entry.Fields, err = json.Marshal(said, json.Deterministic(true)); err != nil {
		return fmt.Errorf("fields of %s: %w", entry.Type, err)
	}
	declared, known := evidence.Types.EvidenceType(entry.Type)
	if !known {
		return fmt.Errorf("there is no evidence type %s", entry.Type)
	}
	if err := declared.CheckFields(entry.Fields); err != nil {
		return fmt.Errorf("fields of %s: %w", entry.Type, err)
	}
	content, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("entry %s: %w", entry.Type, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// write sends an entry to the evidence chain, in the run it belongs to and on K11's own account. The
// identifier of the message is the key of the entry, so a repeat is no second entry.
func (j *Journal) write(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	call := callctx.NewCall(entry.Purpose)
	call.Run = entry.Run
	inRun, cancel := callctx.With(ctx, call)
	defer cancel()
	written, err := j.chain.Write(inRun,
		evidence.Entry{Type: entry.Type, Key: string(message.ID), Fields: entry.Fields})
	if err != nil || entry.Ends == nil {
		return err
	}
	return j.note(ctx, tx, declaration.Attempt(*entry.Ends), written)
}
