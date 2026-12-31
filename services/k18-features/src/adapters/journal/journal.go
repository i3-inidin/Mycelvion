// Package journal is the way of the switches into the evidence chain and to the other components (K18
// LLD part 2, 4.5): it writes the entries k18.feature, finds them again, and publishes the events.
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// kind is the name of the entries and of the event.
const kind = "k18.feature"

// Journal implements switches.Chain and postgres.Announcer.
type Journal struct {
	chain   *evidence.Writer
	written *evidence.Reader
	bus     *events.Bus
	relay   *outbox.Relay
}

// New returns the journal over a database.
func New(
	database *store.Store, chain *evidence.Writer, written *evidence.Reader, bus *events.Bus, log *slog.Logger,
) *Journal {
	made := &Journal{chain: chain, written: written, bus: bus}
	made.relay = outbox.NewRelay(database, log, made.publish)
	return made
}

// Attach publishes events as long as the unit runs. The health report says when some wait.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of the switches", j.relay.Waiting)
	base.Go("events of the switches", j.relay.Run)
}

// Write implements switches.Chain.
func (j *Journal) Write(ctx context.Context, entry switches.Entry) (wire.EvidenceRef, error) {
	return j.chain.Write(ctx, evidence.Entry{Type: kind, Fields: entry})
}

// Since implements switches.Chain. It reads all epochs of the chain.
func (j *Journal) Since(ctx context.Context, since time.Time, take func(found switches.Change) error) error {
	return j.written.Since(ctx, kind, since, func(stored evidence.Stored) error {
		found := switches.Change{Evidence: stored.Reference(), Time: stored.Time}
		if err := json.Unmarshal(stored.Fields, &found.Entry); err != nil {
			return fmt.Errorf("entry %d of the evidence chain: %w", stored.Sequence, err)
		}
		return take(found)
	})
}

// Announce implements postgres.Announcer.
func (j *Journal) Announce(ctx context.Context, tx pgx.Tx, change switches.Change) error {
	event, err := j.bus.New(wire.NewID(), kind, struct {
		Feature          string        `json:"feature"`
		Areas            []wire.Area   `json:"areas"`
		Kind             switches.Kind `json:"change"`
		StateVersion     int64         `json:"state_version"`
		CatalogueVersion string        `json:"catalogue_version,omitzero"`
	}{change.Feature, change.Areas, change.Kind, change.StateVersion, change.CatalogueVersion})
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: kind, Content: content})
}

// publish sends an event of the outbox.
func (j *Journal) publish(ctx context.Context, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
