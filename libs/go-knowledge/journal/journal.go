// Package journal tells the other components what has changed in the knowledge layer (contract
// k09.events.v1). An event waits in the outbox of the change it reports, so there is never a change
// without its event or an event without its change. The proof of a change is not here: K09 writes it to
// the evidence chain before the change applies (I-03).
package journal

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// kind is the kind of the messages in the outbox. Either unit of K09 sends those of both.
const kind = "event"

// Journal announces events.
type Journal struct {
	database *records.Database
	bus      *events.Bus
}

// Attach returns the journal of a unit and sends what waits as long as the unit runs. The health report
// says when events wait because the transport does not take them.
func Attach(base *unit.Base, database *records.Database, bus *events.Bus) *Journal {
	relay := outbox.NewRelay(database.Store, base.Log, func(ctx context.Context, message outbox.Message) error {
		var event events.Event
		if err := json.Unmarshal(message.Content, &event); err != nil {
			return fmt.Errorf("event in the outbox: %w", err)
		}
		return bus.Publish(ctx, event)
	})
	base.Health.AddNotice("events of changes", relay.Waiting)
	base.Go("events of changes", relay.Run)
	return &Journal{database: database, bus: bus}
}

// Announce adds an event to the current change. An event that does not match the contract undoes the
// change, because later it would only hold up all others.
func (j *Journal) Announce(ctx context.Context, name string, data map[string]any) error {
	event, err := j.bus.New(wire.NewID(), name, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", name, err)
	}
	return j.database.Put(ctx, outbox.Message{ID: event.ID, Kind: kind, Content: content})
}
