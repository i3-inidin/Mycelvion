// Package journal proves changes of the catalogue in the evidence chain and tells the other components
// about them (K10 LLD 5.1).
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
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// Journal writes entries of the type k10.catalogue and sends the events of changes.
type Journal struct {
	chain *evidence.Writer
	bus   *events.Bus
	relay *outbox.Relay
}

// New returns the journal over a database.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{chain: chain, bus: bus}
	made.relay = outbox.NewRelay(database, log, made.publish)
	return made
}

// Attach sends events as long as the unit runs. The health report says when some wait.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of the catalogue", j.relay.Waiting)
	base.Go("events of the catalogue", j.relay.Run)
}

// entry has the fields of k10.catalogue.
type entry struct {
	Object   string    `json:"object"`
	ID       string    `json:"id"`
	Change   string    `json:"change"`
	Revision int       `json:"revision"`
	Hash     wire.Hash `json:"config_hash"`
}

// Prove writes a change into the evidence chain while its transaction is still open, so nothing takes
// effect without its proof (I-03). If the transaction fails after that, the entry stands for a change
// without effect; its revision then comes a second time. The events wait in the same transaction.
func (j *Journal) Prove(ctx context.Context, tx pgx.Tx, change catalogue.Change) error {
	text, err := json.Marshal(change.Entry, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode %s: %w", change.Object, err)
	}
	canonical, err := wire.CanonicalJSON(text)
	if err != nil {
		return fmt.Errorf("hash of %s: %w", change.Object, err)
	}
	proof, err := j.chain.Write(ctx, evidence.Entry{Type: "k10.catalogue", Fields: entry{
		change.Object, change.ID, change.Kind, change.Revision, wire.SHA256(canonical),
	}})
	if err != nil {
		return err
	}
	for _, event := range change.Events {
		if err := j.put(ctx, tx, event, proof); err != nil {
			return err
		}
	}
	return nil
}

// put keeps an event until it is published.
func (j *Journal) put(ctx context.Context, tx pgx.Tx, event catalogue.Event, proof wire.EvidenceRef) error {
	data := maps.Clone(event.Data)
	if event.Proven {
		data["evidence"] = proof
	}
	made, err := j.bus.New(wire.NewID(), event.Type, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(made)
	if err != nil {
		return fmt.Errorf("event %s: %w", event.Type, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: made.ID, Kind: event.Type, Content: content})
}

// publish sends an event of the outbox.
func (j *Journal) publish(ctx context.Context, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
