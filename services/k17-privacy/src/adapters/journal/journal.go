// Package journal proves in the evidence chain what K17 does, and tells the other components (K17 LLD
// 3.5). An entry is written before its change takes effect. Events wait in the outbox of the unit's
// database, so that they cannot come apart from the change, whatever fails in between.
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
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
)

// eventKind is the kind of the messages in the outbox.
const eventKind = "event"

// Journal implements postgres.Journal.
type Journal struct {
	chain  *evidence.Writer
	bus    *events.Bus
	events *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{chain: chain, bus: bus}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of data protection", j.events.Waiting)
	base.Go("events of data protection", j.events.Run)
}

// Held proves the last change of a legal hold. The case, the persons and the words stay in K17.
func (j *Journal) Held(ctx context.Context, hold holds.Hold) error {
	last := hold.Last()
	fields := map[string]any{
		"hold": hold.ID, "change": last.Change, "holders": hold.Holders, "persons_count": len(hold.Persons),
	}
	if last.Justification != "" {
		fields["reason_hash"] = wire.SHA256([]byte(last.Justification))
	}
	_, err := j.chain.Write(ctx, evidence.Entry{Type: "k17.legal-hold", Fields: fields})
	return err
}

// ReviewDue tells that somebody has to look whether a hold is still needed.
func (j *Journal) ReviewDue(ctx context.Context, tx pgx.Tx, hold holds.Hold) error {
	return j.tell(ctx, tx, "k17.legal-hold.review-due", map[string]any{
		"hold": hold.ID, "area": hold.Area, "due": wire.At(hold.ReviewDue),
	})
}

// tell adds an event to the transaction of its change. One that does not match the contract is an error
// here and undoes the change, because later it would only hold up all others.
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
