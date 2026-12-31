// Package journal proves the changes of the directory in the evidence chain and then tells the other
// components about them (K02 LLD 7.2). Entry and events wait in the outbox of the unit's database,
// so a change, its proof and its events cannot come apart, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The kinds of messages in the outbox. An entry leads to its events.
const (
	entryKind = "entry"
	eventKind = "event"
)

// Record is what a change leads to: one entry of the evidence chain and the events after it.
type Record struct {
	// Type is a type of k13.event-types.v1.
	Type   string
	Person wire.Pseudonym
	Fields map[string]any
	Events []Event
}

// Event is an event of k02.events.v1.
type Event struct {
	Type string
	Data map[string]any
	// Proven events carry the reference of the entry.
	Proven bool
}

// patience is how long a change may wait for its entry before K02 takes no more changes (K02 LLD 7.2).
const patience = 5 * time.Minute

// Journal writes records and sends them.
type Journal struct {
	store   *store.Store
	chain   *evidence.Writer
	bus     *events.Bus
	entries *outbox.Relay
	events  *outbox.Relay
}

// New returns the journal over a database.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{store: database, chain: chain, bus: bus}
	made.entries = outbox.NewStep(database, log, entryKind, made.prove)
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits
// because K13 or the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("evidence of changes", j.entries.Waiting)
	base.Health.AddNotice("events of changes", j.events.Waiting)
	base.Go("evidence of changes", j.entries.Run)
	base.Go("events of changes", j.events.Run)
}

// Ready reports whether a change may be made now. While the entry of an earlier one has been waiting for
// too long, nothing changes until it is written; the error says why it is not.
func (j *Journal) Ready(ctx context.Context) error {
	var since time.Time
	err := j.store.Read(ctx, func(tx pgx.Tx) (err error) {
		since, err = outbox.Since(ctx, tx, entryKind)
		return err
	})
	if err != nil || since.IsZero() || time.Since(since) < patience {
		return err
	}
	return j.entries.Flush(ctx)
}

// waiting is a record in the outbox, with the run it belongs to. A record about nobody has no person at
// all, because an empty pseudonym cannot be read again.
type waiting struct {
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Trace   callctx.Trace  `json:"trace"`
	Type    string         `json:"type"`
	Person  wire.Pseudonym `json:"person,omitzero"`
	Fields  jsontext.Value `json:"fields"`
	Events  []follower     `json:"events"`
}

// follower is an event that waits for the reference of its entry. Its identifier is given here, so
// that consumers recognise a repeat.
type follower struct {
	ID     wire.ID        `json:"id"`
	Type   string         `json:"type"`
	Data   map[string]any `json:"data"`
	Proven bool           `json:"proven"`
}

// Put adds a record to the transaction of its change. A record that K13 or a consumer would refuse
// is an error here and undoes the change, because later it would only hold up all others.
func (j *Journal) Put(ctx context.Context, tx pgx.Tx, record Record) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return errors.New("a change belongs to a run")
	}
	fields, err := check(record)
	if err != nil {
		return err
	}
	entry := waiting{
		Purpose: call.Purpose, Run: call.Run, Trace: call.Trace,
		Type: record.Type, Person: record.Person, Fields: fields, Events: []follower{},
	}
	for _, event := range record.Events {
		next := follower{ID: wire.NewID(), Type: event.Type, Data: event.Data, Proven: event.Proven}
		if _, err := next.event(j.bus, wire.EvidenceRef{Hash: wire.SHA256(nil)}); err != nil {
			return err
		}
		entry.Events = append(entry.Events, next)
	}
	content, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("record of a change: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// check returns the fields of a record's entry when they match the catalogue of evidence types.
func check(record Record) (jsontext.Value, error) {
	kind, known := evidence.Types.EvidenceType(record.Type)
	if !known {
		return nil, fmt.Errorf("no evidence type %q", record.Type)
	}
	fields, err := json.Marshal(record.Fields, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("fields of %s: %w", record.Type, err)
	}
	if err := kind.CheckFields(fields); err != nil {
		return nil, fmt.Errorf("fields of %s: %w", record.Type, err)
	}
	return fields, nil
}

// event returns the event with the reference of its entry.
func (f follower) event(bus *events.Bus, proof wire.EvidenceRef) (events.Event, error) {
	data := maps.Clone(f.Data)
	if f.Proven {
		data["evidence"] = proof
	}
	return bus.New(f.ID, f.Type, data)
}

// prove writes an entry into the evidence chain and puts its events into the outbox. The identifier
// of the message is the key of the entry, so a repeat is no second entry.
func (j *Journal) prove(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("record in the outbox: %w", err)
	}
	ctx, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	proof, err := j.chain.Write(ctx, evidence.Entry{
		Type: entry.Type, Key: string(message.ID), Fields: entry.Fields, Principal: entry.Person,
	})
	if err != nil {
		return err
	}
	for _, next := range entry.Events {
		event, err := next.event(j.bus, proof)
		if err != nil {
			return err
		}
		event.Time = wire.At(message.Created)
		content, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("event %s: %w", next.Type, err)
		}
		if err := outbox.Put(ctx, tx, outbox.Message{ID: next.ID, Kind: eventKind, Content: content}); err != nil {
			return err
		}
	}
	return nil
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
