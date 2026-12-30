// The steps of policy sets: their entries in the evidence chain (type k03.policy-set), and the events
// that tell the other components about them (k03.policy-set.changed).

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
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// eventKind is the kind of the messages in the outbox.
const eventKind = "event"

// proof has the fields of k03.policy-set.
type proof struct {
	Set           string           `json:"set"`
	Tier          policy.Tier      `json:"tier"`
	Version       int              `json:"version"`
	Change        lifecycle.Change `json:"change"`
	PolicyHash    wire.Hash        `json:"policy_hash"`
	PolicyVersion string           `json:"policy_version"`
}

// news has the data of k03.policy-set.changed.
type news struct {
	Set           string           `json:"set"`
	Tier          policy.Tier      `json:"tier"`
	Area          wire.Area        `json:"area"`
	Version       int              `json:"version"`
	State         lifecycle.State  `json:"state"`
	PolicyVersion string           `json:"policy_version"`
	Evidence      wire.EvidenceRef `json:"evidence"`
}

// RecordStep implements lifecycle.Evidence. Every attempt is an entry of its own: after a step that
// was proven but not kept, another one can follow.
func (j Journal) RecordStep(ctx context.Context, step lifecycle.Step) (wire.EvidenceRef, error) {
	version := step.Version
	return j.Chain.Write(ctx, evidence.Entry{Type: "k03.policy-set", Fields: proof{
		Set: version.Set, Tier: version.Tier, Version: version.Number, Change: step.Change,
		PolicyHash: version.Hash, PolicyVersion: step.PolicyVersion,
	}})
}

// Events tells the other components about steps. An event waits in the outbox of the unit's database,
// so it exists exactly when its step was kept, and it leaves as soon as the transport takes it.
type Events struct {
	bus   *events.Bus
	relay *outbox.Relay
}

// NewEvents returns the events over a database.
func NewEvents(database *store.Store, bus *events.Bus, log *slog.Logger) *Events {
	made := &Events{bus: bus}
	made.relay = outbox.NewRelay(database, log, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something has to wait.
func (e *Events) Attach(base *unit.Base) {
	base.Health.AddNotice("events of policy sets", e.relay.Waiting)
	base.Go("events of policy sets", e.relay.Run)
}

// Put adds the event of a step to the transaction that keeps the step. An event that the contract does
// not allow is an error here, because in the outbox it would hold up all others.
func (e *Events) Put(ctx context.Context, tx pgx.Tx, step lifecycle.Step) error {
	version := step.Version
	event, err := e.bus.New(wire.NewID(), "k03.policy-set.changed", news{
		Set: version.Set, Tier: version.Tier, Area: version.Area, Version: version.Number, State: version.State,
		PolicyVersion: step.PolicyVersion, Evidence: version.Evidence,
	})
	if err != nil {
		return err
	}
	event.Time = version.Changed
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event of a policy set: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: eventKind, Content: content})
}

// publish sends an event.
func (e *Events) publish(ctx context.Context, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return e.bus.Publish(ctx, event)
}
