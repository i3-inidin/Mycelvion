// Package journal proves in the evidence chain what K21 does, and tells the other components of it (K21
// LLD 2 and 2.1). Entries and events about incidents wait in the outbox of the unit's database: an
// incident opens and an agent is halted also while the evidence chain is away.
package journal

import (
	"context"
	"encoding/json/v2"
	"errors"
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
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
)

// The kinds of messages in the outbox. An entry leads to its event, which carries its reference.
const (
	entryKind = "entry"
	eventKind = "event"
)

// Notes is what the journal notes when an entry or an event has arrived, in the transaction that takes
// the message out of the outbox.
type Notes interface {
	// Proven notes the last entry about an incident.
	Proven(ctx context.Context, tx pgx.Tx, incident wire.ID, reference wire.EvidenceRef) error
	// Told notes that a notification is with the event transport.
	Told(ctx context.Context, tx pgx.Tx, notification wire.ID) error
}

// Journal proves and tells changes.
type Journal struct {
	chain   *evidence.Writer
	bus     *events.Bus
	notes   Notes
	entries *outbox.Relay
	events  *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(
	database *store.Store, chain *evidence.Writer, bus *events.Bus, notes Notes, log *slog.Logger,
) *Journal {
	made := &Journal{chain: chain, bus: bus, notes: notes}
	made.entries = outbox.NewStep(database, log, entryKind, made.prove)
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// K13 or the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("evidence of incidents", j.entries.Waiting)
	base.Health.AddNotice("events of incidents", j.events.Waiting)
	base.Go("evidence of incidents", j.entries.Run)
	base.Go("events of incidents", j.events.Run)
}

// waiting is an entry in the outbox, with the run it belongs to and the event that follows it.
type waiting struct {
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2).
	Version  int            `json:"version"`
	Purpose  string         `json:"purpose"`
	Run      wire.ID        `json:"run"`
	Trace    callctx.Trace  `json:"trace"`
	Incident wire.ID        `json:"incident"`
	Fields   map[string]any `json:"fields"`
	Event    *news          `json:"event,omitzero"`
}

// news is an event that does not know its proof yet.
type news struct {
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
	// Notification is the consequence that is done with this event.
	Notification wire.ID `json:"notification,omitzero"`
}

// ready is an event in the outbox.
type ready struct {
	Event        events.Event `json:"event"`
	Notification wire.ID      `json:"notification,omitzero"`
}

// Changed adds the proof of a change to its transaction, and with it the event. What does not match the
// contracts is an error here and undoes the change, because later it would only hold up all others.
func (j *Journal) Changed(
	ctx context.Context, tx pgx.Tx, incident incidents.Incident, change incidents.Change,
) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return errors.New("a change of an incident belongs to a run")
	}
	entry := waiting{
		Purpose: call.Purpose, Run: call.Run, Trace: call.Trace, Incident: incident.ID,
		Fields: fieldsOf(incident, change), Event: newsOf(incident, change),
	}
	var err error
	if entry.Version, err = j.check(entry); err != nil {
		return fmt.Errorf("incident %s, %s: %w", incident.ID, change.What, err)
	}
	return put(ctx, tx, entryKind, wire.NewID(), entry)
}

// Prove writes what a person did with an incident into the evidence chain at once, because nothing of it
// may take effect without its proof. The event follows after the transaction.
func (j *Journal) Prove(
	ctx context.Context, tx pgx.Tx, incident incidents.Incident, change incidents.Change,
) (wire.EvidenceRef, error) {
	reference, err := j.chain.Write(ctx, evidence.Entry{Type: incidentEntry, Fields: fieldsOf(incident, change)})
	if err != nil {
		return reference, err
	}
	if err := j.notes.Proven(ctx, tx, incident.ID, reference); err != nil {
		return reference, err
	}
	about := newsOf(incident, change)
	if about == nil {
		return reference, nil
	}
	event, err := j.event(*about, reference)
	if err != nil {
		return reference, err
	}
	return reference, put(ctx, tx, eventKind, event.ID, ready{Event: event})
}

// check reports whether an entry and its event will be taken, and returns the version of the type that the entry fits.
func (j *Journal) check(entry waiting) (version int, err error) {
	written, err := json.Marshal(entry.Fields)
	if err != nil {
		return 0, err
	}
	declared, known := evidence.Types.EvidenceType(incidentEntry)
	if !known {
		return 0, errors.New("there is no evidence type " + incidentEntry)
	}
	if err := declared.CheckFields(written); err != nil {
		return 0, err
	}
	if entry.Event == nil {
		return declared.Version, nil
	}
	// The reference to the entry is not known yet; any other shows whether the rest is right.
	_, err = j.event(*entry.Event, wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(written)})
	return declared.Version, err
}

// event returns an event with its proof.
func (j *Journal) event(about news, proof wire.EvidenceRef) (events.Event, error) {
	about.Data["evidence"] = proof
	made, err := j.bus.New(wire.NewID(), about.Type, about.Data)
	delete(about.Data, "evidence")
	return made, err
}

// prove writes an entry into the evidence chain. The ID of the message is the key of the entry, so a
// repeat is no second entry.
func (j *Journal) prove(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	call, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	reference, err := j.chain.Write(call, evidence.Entry{
		Type: incidentEntry, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
	})
	if err != nil {
		return err
	}
	if err := j.notes.Proven(ctx, tx, entry.Incident, reference); err != nil {
		return err
	}
	if entry.Event == nil {
		return nil
	}
	event, err := j.event(*entry.Event, reference)
	if err != nil {
		return err
	}
	return put(ctx, tx, eventKind, event.ID, ready{Event: event, Notification: entry.Event.Notification})
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var told ready
	if err := json.Unmarshal(message.Content, &told); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	if err := j.bus.Publish(ctx, told.Event); err != nil {
		return err
	}
	if told.Notification == "" {
		return nil
	}
	return j.notes.Told(ctx, tx, told.Notification)
}

// put adds a message to the outbox.
func put(ctx context.Context, tx pgx.Tx, kind string, id wire.ID, content any) error {
	text, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("%s for the outbox: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: id, Kind: kind, Content: text})
}
