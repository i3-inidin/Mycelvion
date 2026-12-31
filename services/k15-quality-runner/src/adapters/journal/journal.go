// Package journal tells the other components what a quality run has found to be worse (K15 LLD 4.4;
// contract k15.events.v1). The events wait in the outbox of the unit's database, so they go out exactly
// when the run is kept, also after the event transport was away.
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
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

// waiting is the name of the outbox in the health report.
const waiting = "events of quality runs"

// Journal implements postgres.Teller.
type Journal struct {
	bus   *events.Bus
	relay *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{bus: bus}
	made.relay = outbox.NewRelay(database, log, made.publish)
	return made
}

// Attach publishes what waits as long as the unit runs. The health report says when the event transport
// does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice(waiting, j.relay.Waiting)
	base.Go(waiting, j.relay.Run)
}

// regression is the content of the event.
type regression struct {
	Run             wire.ID        `json:"run"`
	TestSet         string         `json:"test_set"`
	Area            wire.Area      `json:"area"`
	Metric          judging.Metric `json:"metric"`
	Before          float64        `json:"before"`
	After           float64        `json:"after"`
	RightsViolation bool           `json:"rights_violation"`
}

// Worse implements postgres.Teller.
func (j *Journal) Worse(ctx context.Context, tx pgx.Tx, run running.Run, found judging.Regression) error {
	event, err := j.bus.New(wire.NewID(), "k15.quality.regression", regression{
		Run: run.ID, TestSet: run.TestSet, Area: run.Area, Metric: found.Metric, Before: found.Before,
		After: found.After, RightsViolation: found.Metric == judging.RightsViolations,
	})
	if err != nil {
		return err
	}
	text, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event for the outbox: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: event.Type, Content: text})
}

// publish sends an event. Its ID stays the same when it is sent again.
func (j *Journal) publish(ctx context.Context, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
