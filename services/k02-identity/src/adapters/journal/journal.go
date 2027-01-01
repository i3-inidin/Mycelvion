// Package journal proves the changes of K02's database in the evidence chain and then tells the other
// components about them (K02 LLD 7.2). What people decide over the interface is proven before it takes
// effect. What follows from the IDM or from a date takes effect at once; its entry waits in the outbox of
// the database, in the transaction of the change, so the two cannot come apart, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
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
	Type string
	// Person is whom a change of the directory is about, whoever brings it. Somebody who decides something
	// over the interface is named by their token, and then this is empty.
	Person wire.Pseudonym
	Fields map[string]any
	// Others are the parts of the entry about other people. Only an entry of Prove can have them.
	Others []evidence.Person
	Events []Event
}

// Event is an event of k02.events.v1.
type Event struct {
	Type string
	Data map[string]any
	// Proven events carry the reference of the entry.
	Proven bool
}

// atOnce is how many entries K13 takes in one call (K13 LLD 3.1).
const atOnce = 500

// errNeverWaits says that an entry does not go through the outbox.
var errNeverWaits = errors.New("such an entry is written at once and never waits in the outbox")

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
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2). One from
	// before K02 kept it has none and goes out with that of today.
	Version int            `json:"version"`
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
	fields, version, err := check(record)
	if err != nil {
		return err
	}
	if len(record.Others) > 0 {
		return fmt.Errorf("%s: an entry that waits names nobody else", record.Type)
	}
	next, err := j.followers(record)
	if err != nil {
		return err
	}
	content, err := json.Marshal(waiting{
		Version: version, Purpose: call.Purpose, Run: call.Run, Trace: call.Trace,
		Type: record.Type, Person: record.Person, Fields: fields, Events: next,
	})
	if err != nil {
		return fmt.Errorf("record of a change: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// Prove writes the entry of a change that somebody has decided or asked for, and puts its events into
// the transaction of the change. Without the entry there is an error, and the change must not take effect
// (I-03). It returns the proof.
func (j *Journal) Prove(ctx context.Context, tx pgx.Tx, record Record) (wire.EvidenceRef, error) {
	next, err := j.followers(record)
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	proof, err := j.chain.Write(ctx, record.entry())
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	return proof, j.announce(ctx, tx, next, proof, time.Now())
}

// ProveAll does what Prove does for several records, in their order and with few calls. It returns the proof of
// the last one.
func (j *Journal) ProveAll(ctx context.Context, tx pgx.Tx, records []Record) (last wire.EvidenceRef, err error) {
	next, entries := make([][]follower, len(records)), make([]evidence.Entry, len(records))
	for index, record := range records {
		if next[index], err = j.followers(record); err != nil {
			return wire.EvidenceRef{}, err
		}
		entries[index] = record.entry()
	}
	proofs := make([]wire.EvidenceRef, 0, len(records))
	for some := range slices.Chunk(entries, atOnce) {
		written, err := j.chain.WriteAll(ctx, some)
		if err != nil {
			return wire.EvidenceRef{}, err
		}
		proofs = append(proofs, written...)
	}
	for index, proof := range proofs {
		if err := j.announce(ctx, tx, next[index], proof, time.Now()); err != nil {
			return wire.EvidenceRef{}, err
		}
		last = proof
	}
	return last, nil
}

// entry returns the entry of a record that somebody has decided or asked for.
func (r Record) entry() evidence.Entry {
	return evidence.Entry{Type: r.Type, Fields: r.Fields, Persons: r.Others, Principal: r.Person}
}

// followers returns the events of a record as they wait for the reference of its entry. One that its
// consumers would refuse is an error, before anything is proven.
func (j *Journal) followers(record Record) ([]follower, error) {
	made := make([]follower, len(record.Events))
	for index, event := range record.Events {
		made[index] = follower{ID: wire.NewID(), Type: event.Type, Data: event.Data, Proven: event.Proven}
		if _, err := made[index].event(j.bus, wire.EvidenceRef{Hash: wire.SHA256(nil)}); err != nil {
			return nil, err
		}
	}
	return made, nil
}

// announce puts events into the outbox, with the reference of their entry and the time of the change.
func (j *Journal) announce(
	ctx context.Context, tx pgx.Tx, next []follower, proof wire.EvidenceRef, changed time.Time,
) error {
	for _, each := range next {
		event, err := each.event(j.bus, proof)
		if err != nil {
			return err
		}
		event.Time = wire.At(changed)
		content, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("event %s: %w", each.Type, err)
		}
		if err := outbox.Put(ctx, tx, outbox.Message{ID: each.ID, Kind: eventKind, Content: content}); err != nil {
			return err
		}
	}
	return nil
}

// check returns the fields of a record's entry when it may wait and they match the catalogue of evidence types, and
// the version of the type that they fit.
func check(record Record) (fields jsontext.Value, version int, err error) {
	kind, known := evidence.Types.EvidenceType(record.Type)
	if !known {
		return nil, 0, fmt.Errorf("no evidence type %q", record.Type)
	}
	if fields, err = json.Marshal(record.Fields, json.Deterministic(true)); err != nil {
		return nil, 0, fmt.Errorf("fields of %s: %w", record.Type, err)
	}
	if err := kind.CheckFields(fields); err != nil {
		return nil, 0, fmt.Errorf("fields of %s: %w", record.Type, err)
	}
	if !mayWait(record.Type, fields) {
		return nil, 0, fmt.Errorf("%s: %w", record.Type, errNeverWaits)
	}
	return fields, kind.Version, nil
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
	if !mayWait(entry.Type, entry.Fields) {
		return fmt.Errorf("record %s in the outbox, type %.80q: %w", message.ID, entry.Type, errNeverWaits)
	}
	ctx, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	proof, err := j.chain.Write(ctx, evidence.Entry{
		Type: entry.Type, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
		Principal: entry.Person,
	})
	if err != nil {
		return err
	}
	return j.announce(ctx, tx, entry.Events, proof, message.Created)
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
