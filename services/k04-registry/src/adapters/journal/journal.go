// Package journal proves the changes of the registry in the evidence chain and tells the other
// components about them (K04 LLD 3, step 4). The entry of a change is in the chain before the change
// takes effect (I-03); its event waits in the outbox, in the transaction of the change.
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"maps"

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

// Entry proves what happened to an entry and announces it.
func (j *Journal) Entry(ctx context.Context, tx pgx.Tx, happened registry.Event, entry registry.Entry) error {
	_, err := j.write(ctx, tx, change{
		kind: "k04.entry", both: about(entry, happened),
		proof:   map[string]any{"risk_class": entry.Risk, "purpose": entry.Purpose},
		persons: people(entry),
	})
	return err
}

// Version proves that an entry has a new version and announces it.
func (j *Journal) Version(ctx context.Context, tx pgx.Tx, entry registry.Entry, version registry.Version) error {
	made := change{kind: "k04.entry", both: about(entry, registry.VersionAdded), proof: map[string]any{
		"risk_class": entry.Risk, "purpose": entry.Purpose, "manifest_hash": version.Hash, "origin": version.Origin,
	}}
	made.both["version"] = version.Number
	if version.TestRun != "" {
		made.proof["test_run"] = version.TestRun
	}
	_, err := j.write(ctx, tx, made)
	return err
}

// Admission proves what happened to an admission and announces it. It returns the proof.
func (j *Journal) Admission(
	ctx context.Context, tx pgx.Tx, happened registry.Event, admission registry.Admission,
) (wire.EvidenceRef, error) {
	limits, err := wire.Canonical(admission.Limits)
	if err != nil {
		return wire.EvidenceRef{}, fmt.Errorf("limits of admission %s: %w", admission.ID, err)
	}
	made := change{
		kind: "k04.admission",
		both: map[string]any{
			"admission": admission.ID, "entry": admission.Entry, "kind": admission.About.Kind,
			"version": admission.Number, "area": admission.Area,
		},
		proof: map[string]any{
			"change": happened, "risk_class": admission.About.Risk, "limits_hash": wire.SHA256(limits),
			"manifest_hash": admission.Hash, "valid_until": wire.At(admission.Until.End()),
		},
		event: map[string]any{
			"subject": admission.About.Subject, "state": admission.State, "valid_until": admission.Until,
		},
	}
	if admission.Reason != "" {
		made.proof["reason_hash"] = wire.SHA256([]byte(admission.Reason))
	}
	if admission.InheritedFrom != "" {
		made.proof["inherited_from"] = admission.InheritedFrom
	}
	if admission.Incident != "" {
		made.both["incident"] = admission.Incident
	}
	return j.write(ctx, tx, made)
}

// about returns what evidence and event say about an entry.
func about(entry registry.Entry, happened registry.Event) map[string]any {
	return map[string]any{
		"entry": entry.ID, "kind": entry.Kind, "subject": entry.Subject, "area": entry.Area, "change": happened,
	}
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

// change is what the journal says about one change.
type change struct {
	// kind is the type of the evidence entry; that of the event is the same with .changed.
	kind string
	// both is what evidence and event say, the others what only one of them says.
	both, proof, event map[string]any
	persons            []evidence.Person
}

// write proves a change and puts its event into the outbox. Without the proof there is an error, and the
// change must not take effect.
func (j *Journal) write(ctx context.Context, tx pgx.Tx, made change) (wire.EvidenceRef, error) {
	fields := maps.Clone(made.both)
	maps.Copy(fields, made.proof)
	proof, err := j.chain.Write(ctx, evidence.Entry{Type: made.kind, Fields: fields, Persons: made.persons})
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	told := maps.Clone(made.both)
	maps.Copy(told, made.event)
	told["evidence"] = proof
	event, err := j.bus.New(wire.NewID(), made.kind+".changed", told)
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return wire.EvidenceRef{}, fmt.Errorf("event %s: %w", event.Type, err)
	}
	return proof, outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: eventKind, Content: content})
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
