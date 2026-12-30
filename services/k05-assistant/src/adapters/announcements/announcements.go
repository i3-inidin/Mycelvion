// Package announcements tells other components that a question has an answer, and that somebody has rated one
// (contract k05.events.v1): K12 for its record of the run, K15 for the quality. An event has references and
// classes, never a text. It waits in the outbox of the unit's database, so that it cannot come apart from the
// answer.
package announcements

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
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

const (
	// name is what the unit calls this part of its work.
	name = "events of answers"
	// kind is that of the messages in the outbox.
	kind      = "event"
	delivered = "k05.answer.delivered"
	rated     = "k05.answer.feedback"
)

// Announcements puts events into the outbox and sends them. It implements postgres.Announcer.
type Announcements struct {
	bus   *events.Bus
	relay *outbox.Relay
}

// New returns the announcements over the database of the unit.
func New(database *store.Store, bus *events.Bus, log *slog.Logger) *Announcements {
	made := &Announcements{bus: bus}
	made.relay = outbox.NewStep(database, log, kind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when the event transport does not
// take it.
func (a *Announcements) Attach(base *unit.Base) {
	base.Health.AddNotice(name, a.relay.Waiting)
	base.Go(name, a.relay.Run)
}

// deliveredData is the content of k05.answer.delivered.
type deliveredData struct {
	Answer        wire.ID            `json:"answer"`
	Run           wire.ID            `json:"run"`
	Outcome       answers.Outcome    `json:"outcome"`
	Abstention    answers.Abstention `json:"abstention,omitzero"`
	Status        answers.Status     `json:"status,omitzero"`
	Claims        int                `json:"claims"`
	DroppedClaims int                `json:"dropped_claims"`
	Latency       int64              `json:"latency_ms"`
	Task          string             `json:"task,omitzero"`
	QuestionClass string             `json:"question_class,omitzero"`
	Evidence      wire.EvidenceRef   `json:"evidence"`
}

// Delivered implements postgres.Announcer.
func (a *Announcements) Delivered(
	ctx context.Context, tx pgx.Tx, turn conversations.Turn, notice conversations.Notice,
) error {
	return a.put(ctx, tx, delivered, deliveredData{
		Answer: turn.Answer.ID, Run: turn.Run, Outcome: turn.Answer.Outcome, Abstention: turn.Answer.Abstention,
		Status: turn.Answer.Status, Claims: len(turn.Answer.Claims), DroppedClaims: notice.Dropped,
		Latency: notice.Latency.Milliseconds(), Task: notice.Task, QuestionClass: notice.QuestionClass,
		Evidence: turn.Answer.Evidence,
	})
}

// Rated implements postgres.Announcer.
func (a *Announcements) Rated(ctx context.Context, tx pgx.Tx, given rating.Rating) error {
	return a.put(ctx, tx, rated, struct {
		Answer    wire.ID `json:"answer"`
		Class     string  `json:"class"`
		Corrected bool    `json:"corrected"`
	}{given.Answer, given.Class, given.Correction != ""})
}

// put adds an event to a transaction. One that does not match the contract is an error here, because later
// it would only hold up all others.
func (a *Announcements) put(ctx context.Context, tx pgx.Tx, kindOfEvent string, data any) error {
	id := wire.NewID()
	event, err := a.bus.New(id, kindOfEvent, data)
	if err != nil {
		return err
	}
	content, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("event %s: %w", kindOfEvent, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: id, Kind: kind, Content: content})
}

// publish sends an event.
func (a *Announcements) publish(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	return a.bus.Publish(ctx, event)
}
