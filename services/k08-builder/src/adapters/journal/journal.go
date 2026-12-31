// Package journal proves the verdicts on test runs in the evidence chain, and tells the other components about them
// and about published drafts (K08 LLD 4 and 5). The proof is in the chain before the verdict takes effect (I-03); an
// event waits in the outbox, in the transaction of what it is about.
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
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// eventKind is the kind of messages in the outbox that are events.
const eventKind = "event"

// Journal proves verdicts, and announces them and what is published.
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

// Attach sends the events as long as the unit runs. The health report says when they wait because the event
// transport does not take them.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events", j.events.Waiting)
	base.Go("events", j.events.Run)
}

// Prove writes the verdict on a run into the evidence chain. Run and report together are the key of the entry:
// a verdict that could not be saved afterwards is not written a second time. What was tested is in the report.
func (j *Journal) Prove(ctx context.Context, run runs.Run) (wire.EvidenceRef, error) {
	fields := map[string]any{
		"test_run": run.ID, "subject": run.Draft, "reason": run.Reason, "result": run.State,
		"report_hash": run.ReportHash,
	}
	if run.Reason == runs.Revalidation {
		// The chain takes no "@" in a name.
		fields["subject"], fields["incident"] = string(run.Entry)+"/"+run.Plan.Version, run.Incident
	}
	return j.chain.Write(ctx, evidence.Entry{
		Type: "k08.test-run", Key: string(run.ID) + "/" + string(run.ReportHash), Fields: fields,
	})
}

// Announce puts the event about a verdict into the outbox. K04 waits for another one after an incident.
func (j *Journal) Announce(ctx context.Context, tx pgx.Tx, run runs.Run) error {
	err := j.put(ctx, tx, "k08.test-run.completed", map[string]any{
		"test_run": run.ID, "entry": run.Entry, "subject": run.Subject, "reason": run.Reason, "result": run.State,
		"should_score": run.Report.Score, "cost_cents": run.Report.Cost, "median_ms": run.Report.Median(),
		"evidence": run.Evidence,
	})
	if err != nil || run.Reason != runs.Revalidation {
		return err
	}
	return j.put(ctx, tx, "k08.revalidation."+string(run.State), map[string]any{
		"revalidation": run.Revalidation, "entry": run.Entry, "version": run.Plan.Version, "incident": run.Incident,
		"test_run": run.ID,
	})
}

// AnnounceVersion puts the event about a published draft into the outbox. K04 has proven the version itself.
func (j *Journal) AnnounceVersion(ctx context.Context, tx pgx.Tx, version runs.Published) error {
	return j.put(ctx, tx, "k08.published", map[string]any{
		"entry": version.Entry, "version": version.Version, "test_run": version.Run,
	})
}

// put puts an event into the outbox.
func (j *Journal) put(ctx context.Context, tx pgx.Tx, kind string, data map[string]any) error {
	event, err := j.bus.New(wire.NewID(), kind, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: event.ID, Kind: eventKind, Content: content})
}

// publish sends an event.
func (j *Journal) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return j.bus.Publish(ctx, event)
}
