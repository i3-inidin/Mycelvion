// Package journal proves the changes of the registry in the evidence chain and tells the other
// components about them (K04 LLD 3, step 4). The entry of a change is in the chain before the change
// takes effect (I-03); its event waits in the outbox, in the transaction of the change.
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
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// eventKind is the kind of messages in the outbox that are events.
const eventKind = "event"

// Journal proves and announces changes.
type Journal struct {
	chain  *evidence.Writer
	bus    *events.Bus
	events *outbox.Relay
}

// New returns the journal over a database.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{chain: chain, bus: bus}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends the events as long as the unit runs. The health report says when they wait because the
// event transport does not take them.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of changes", j.events.Waiting)
	base.Go("events of changes", j.events.Run)
}

// Entry proves what happened to an entry and announces it. Without the proof there is an error, and the
// change must not take effect.
func (j *Journal) Entry(ctx context.Context, tx pgx.Tx, happened registry.Event, entry registry.Entry) error {
	proof, err := j.chain.Write(ctx, evidence.Entry{
		Type: "k04.entry",
		Fields: map[string]any{
			"entry": entry.ID, "kind": entry.Kind, "subject": entry.Subject, "area": entry.Area,
			"change": happened, "risk_class": entry.Risk, "purpose": entry.Purpose,
		},
		Persons: people(entry),
	})
	if err != nil {
		return err
	}
	return j.announce(ctx, tx, "k04.entry.changed", map[string]any{
		"entry": entry.ID, "kind": entry.Kind, "subject": entry.Subject, "area": entry.Area,
		"change": happened, "evidence": proof,
	})
}

// people returns who answers for an entry, as personal parts of its evidence: one for each person.
func people(entry registry.Entry) []evidence.Person {
	if entry.Owner == entry.Responsible {
		return []evidence.Person{{Pseudonym: entry.Owner, Fields: map[string]any{
			"owner": entry.Owner, "responsible": entry.Responsible,
		}}}
	}
	return []evidence.Person{
		{Pseudonym: entry.Owner, Fields: map[string]any{"owner": entry.Owner}},
		{Pseudonym: entry.Responsible, Fields: map[string]any{"responsible": entry.Responsible}},
	}
}

// announce puts an event into the outbox.
func (j *Journal) announce(ctx context.Context, tx pgx.Tx, kind string, data map[string]any) error {
	event, err := j.bus.New(wire.NewID(), kind, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: eventKind, Content: content})
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
