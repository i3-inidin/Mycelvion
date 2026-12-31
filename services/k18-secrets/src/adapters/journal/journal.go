// Package journal is the way of the secrets into the evidence chain and to their holders (K18 LLD part
// 3, 4.2 and 4.3): it writes the entries k18.secret, finds them again, and publishes the events.
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	// proof is the type of the entries, news that of the events.
	proof = "k18.secret"
	news  = "k18.secret.changed"
	// atOnce is how many entries go to the evidence chain in one call.
	atOnce = 100
)

// Journal implements secrets.Chain and postgres.Announcer.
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
	base.Health.AddNotice("events of the secrets", j.relay.Waiting)
	base.Go("events of the secrets", j.relay.Run)
}

// Write implements secrets.Chain.
func (j *Journal) Write(ctx context.Context, entry secrets.Entry) (wire.EvidenceRef, error) {
	return j.chain.Write(ctx, evidence.Entry{Type: proof, Fields: entry})
}

// WriteAll implements secrets.Chain.
func (j *Journal) WriteAll(ctx context.Context, entries []secrets.Entry) error {
	for some := range slices.Chunk(entries, atOnce) {
		batch := make([]evidence.Entry, len(some))
		for index, entry := range some {
			batch[index] = evidence.Entry{Type: proof, Fields: entry}
		}
		if _, err := j.chain.WriteAll(ctx, batch); err != nil {
			return err
		}
	}
	return nil
}

// Since implements secrets.Chain. It reads all epochs of the chain.
func (j *Journal) Since(ctx context.Context, since time.Time, take func(found secrets.Proven) error) error {
	return j.written.Since(ctx, proof, since, func(stored evidence.Stored) error {
		found := secrets.Proven{Person: stored.Principal, Time: stored.Time, Evidence: stored.Reference()}
		if err := json.Unmarshal(stored.Fields, &found.Entry); err != nil {
			return fmt.Errorf("entry %d of the evidence chain: %w", stored.Sequence, err)
		}
		return take(found)
	})
}

// Announce implements postgres.Announcer.
func (j *Journal) Announce(ctx context.Context, tx pgx.Tx, told secrets.News) error {
	event, err := j.bus.New(wire.NewID(), news, told)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", news, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: news, Content: content})
}

// publish sends an event of the outbox.
func (j *Journal) publish(ctx context.Context, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
