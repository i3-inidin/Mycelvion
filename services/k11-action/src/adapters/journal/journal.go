// Package journal tells other components what happens to declarations and referrals (contract
// k11.events.v1). The events wait in the outbox of the unit's database, so they cannot come apart from the
// change, whatever fails in between.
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
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

// eventKind is the kind of the events in the outbox.
const eventKind = "event"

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

// Journal writes events into the outbox and sends them. It implements postgres.Journal.
type Journal struct {
	bus    Bus
	events *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, bus Bus, log *slog.Logger) *Journal {
	made := &Journal{bus: bus}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of actions", j.events.Waiting)
	base.Go("events of actions", j.events.Run)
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
