// Package journal tells other components what happens to declarations, executions and rules: everybody
// who follows the events (contract k11.events.v1), the evidence chain what ends without a call or while
// nobody can call it off, and K16 what an action has used of its limits. All of it waits in the outbox of the
// unit's database, so it cannot come apart from the change, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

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
	roomKind  = "room"
)

// The events of k11.events.v1 about declarations.
const (
	referralChanged = "k11.referral.changed"
	contentRejected = "k11.content.rejected"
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

// Limits hears what became of an action that K16 holds room for; budget.Limits does.
type Limits interface {
	Close(ctx context.Context, reservation wire.ID, counts bool) error
}

// Notes keeps the entries that prove something; postgres.Notes does.
type Notes interface {
	End(ctx context.Context, tx pgx.Tx, at declaration.Attempt, entry wire.EvidenceRef) error
	Outcome(ctx context.Context, tx pgx.Tx, id wire.ID, entry wire.EvidenceRef) error
	Rule(ctx context.Context, tx pgx.Tx, id string, version int, entry wire.EvidenceRef) error
}

// Others are those whom the journal writes to.
type Others struct {
	Bus    Bus
	Chain  Chain
	Limits Limits
	Notes  Notes
}

// Journal writes messages into the outbox and sends them. It implements postgres.Journal.
type Journal struct {
	to      Others
	events  *outbox.Relay
	entries *outbox.Relay
	rooms   *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, others Others, log *slog.Logger) *Journal {
	made := &Journal{to: others}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	made.entries = outbox.NewStep(database, log, entryKind, made.write)
	made.rooms = outbox.NewStep(database, log, roomKind, made.close)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// the event transport, K13 or K16 does not take it.
func (j *Journal) Attach(base *unit.Base) {
	for name, relay := range map[string]*outbox.Relay{
		"events of actions": j.events, "evidence of actions": j.entries, "limits of actions": j.rooms,
	} {
		base.Health.AddNotice(name, relay.Waiting)
		base.Go(name, relay.Run)
	}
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
	stage := "decision"
	if denied.Token.ID != "" {
		// It was allowed before, and got its action token.
		stage = "execution"
	}
	return j.tell(ctx, tx, contentRejected, map[string]any{
		"declaration": denied.ID, "agent": denied.Acting, "action": denied.Action, "rules": denied.Decision.Rules,
		"stage": stage, "evidence": denied.Decision.Evidence,
	})
}

// tell adds an event to the transaction of its change. One that does not match the contract is an error here
// and undoes the change, because later it would only hold up all others.
func (j *Journal) tell(ctx context.Context, tx pgx.Tx, kind string, data map[string]any) error {
	id := wire.NewID()
	event, err := j.to.Bus.New(id, kind, data)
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
	return j.to.Bus.Publish(ctx, event)
}
