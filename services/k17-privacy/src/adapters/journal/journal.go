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
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	// eventKind is the kind of the messages in the outbox.
	eventKind = "event"
	// openedEvent asks holders for the first time.
	openedEvent = "k17.request.opened"
)

// Told marks in the transaction that the event of an opened request is out; postgres.Told does.
type Told func(ctx context.Context, tx pgx.Tx, request wire.ID) error

// Journal implements postgres.Journal.
type Journal struct {
	chain  *evidence.Writer
	own    *evidence.Reader
	bus    *events.Bus
	told   Told
	events *outbox.Relay
}

// Chain is the way to the evidence chain: what K17 writes there, and what it finds of its own.
type Chain struct {
	Write *evidence.Writer
	Read  *evidence.Reader
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain Chain, bus *events.Bus, told Told, log *slog.Logger) *Journal {
	made := &Journal{chain: chain.Write, own: chain.Read, bus: bus, told: told}
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("events of data protection", j.events.Waiting)
	base.Go("events of data protection", j.events.Run)
}

// Held proves the last change of a legal hold and returns the entry. The case, the persons and the words
// stay in K17.
func (j *Journal) Held(ctx context.Context, hold holds.Hold) (wire.EvidenceRef, error) {
	last := hold.Last()
	fields := map[string]any{
		"hold": hold.ID, "change": last.Change, "holders": hold.Holders, "persons_count": len(hold.Persons),
	}
	if last.Justification != "" {
		fields["reason_hash"] = wire.SHA256([]byte(last.Justification))
	}
	return j.chain.Write(ctx, evidence.Entry{Type: "k17.legal-hold", Fields: fields})
}

// ReviewDue tells that somebody has to look whether a hold is still needed.
func (j *Journal) ReviewDue(ctx context.Context, tx pgx.Tx, hold holds.Hold) error {
	return j.tell(ctx, tx, "k17.legal-hold.review-due", map[string]any{
		"hold": hold.ID, "area": hold.Area, "due": wire.At(hold.ReviewDue),
	})
}

// Reviewed tells that people have decided whether a hold is still needed.
func (j *Journal) Reviewed(ctx context.Context, tx pgx.Tx, hold holds.Hold, entry wire.EvidenceRef) error {
	result := "kept"
	if hold.State == holds.Released {
		result = "released"
	}
	return j.tell(ctx, tx, "k17.legal-hold.reviewed", map[string]any{
		"hold": hold.ID, "area": hold.Area, "result": result, "evidence": entry,
	})
}

// Changed proves a step of a data request. Only an opening for somebody else names a person, in the part
// that K13 encrypts for them; the person who acts is in the token.
func (j *Journal) Changed(
	ctx context.Context, request requests.Request, step requests.Step,
) (wire.EvidenceRef, error) {
	fields := map[string]any{"request": request.ID, "kind": request.Kind, "change": step.Change}
	entry := evidence.Entry{Type: "k17.request", Fields: fields}
	switch step.Change {
	case requests.WasOpened:
		fields["due"] = wire.At(request.Due)
		if request.OnBehalf() {
			entry.Persons = []evidence.Person{{
				Pseudonym: request.Subject, Fields: map[string]any{"on_behalf": true},
			}}
		}
	case requests.WasConfirmed, requests.WasRepeated:
		fields["holder"], fields["result"] = step.Holder, step.Result
	case requests.WasDelayed:
		fields["missing"] = step.Missing
	case requests.WasSettled:
		fields["holder"], fields["objects_count"] = step.Holder, len(step.Erase)
		if len(step.Erase) > 0 {
			list, err := wire.Canonical(step.Erase)
			if err != nil {
				return wire.EvidenceRef{}, fmt.Errorf("list of the objects: %w", err)
			}
			fields["objects_hash"] = wire.SHA256(list)
		}
	case requests.WasCompleted:
		fields["proof_hash"] = step.Proof
	}
	if step.Reason != "" {
		fields["reason_hash"] = wire.SHA256([]byte(step.Reason))
	}
	return j.chain.Write(ctx, entry)
}

// Ask tells holders to act, in the first round with the entry of the opening and later with that of the
// last new round.
func (j *Journal) Ask(ctx context.Context, tx pgx.Tx, request requests.Request, asking requests.Asking) error {
	kind, entry := openedEvent, request.Evidence
	if asking.Round > 1 {
		kind, entry = "k17.request.resumed", request.Resumed
	}
	return j.tell(ctx, tx, kind, map[string]any{
		"request": request.ID, "kind": request.Kind, "subject": request.Subject, "holders": asking.Holders,
		"due": wire.At(request.Due), "round": asking.Round, "evidence": entry,
	})
}

// Late tells that holders are missing for too long.
func (j *Journal) Late(
	ctx context.Context, tx pgx.Tx, request requests.Request, missing []string, entry wire.EvidenceRef,
) error {
	return j.tell(ctx, tx, "k17.request.delayed", map[string]any{
		"request": request.ID, "kind": request.Kind, "due": wire.At(request.Due), "missing": missing,
		"evidence": entry,
	})
}

// Erased proves that nothing of a person is left: every holder has erased, and K18 has destroyed the keys.
func (j *Journal) Erased(ctx context.Context, request requests.Request) (wire.EvidenceRef, error) {
	return j.chain.Write(ctx, evidence.Entry{Type: "k17.erasure", Fields: map[string]any{
		"request": request.ID, "destruction_certificates": request.Certificates(),
	}})
}

// Configured proves a change of a setting or of the fact sheet. Who has changed it is in the token.
func (j *Journal) Configured(ctx context.Context, object, change string, hash wire.Hash) error {
	_, err := j.chain.Write(ctx, evidence.Entry{Type: "k17.configuration", Fields: map[string]any{
		"object": object, "change": change, "config_hash": hash,
	}})
	return err
}

// SheetChanged tells that the fact sheet reads differently.
func (j *Journal) SheetChanged(ctx context.Context, tx pgx.Tx, hash wire.Hash) error {
	return j.tell(ctx, tx, "k17.fact-sheet.changed", map[string]any{"hash": hash})
}

// HandedOver proves that somebody gets a page of what a holder has about the person of a request. Who that is
// stands in the token.
func (j *Journal) HandedOver(ctx context.Context, request wire.ID, holder string) error {
	_, err := j.chain.Write(ctx, evidence.Entry{Type: "k17.access-request", Fields: map[string]any{
		"request": request, "scope": holder,
	}})
	return err
}

// Ended tells that a request has ended.
func (j *Journal) Ended(ctx context.Context, tx pgx.Tx, request requests.Request, entry wire.EvidenceRef) error {
	kind := "k17.request.completed"
	if request.Refused {
		kind = "k17.request.rejected"
	}
	return j.tell(ctx, tx, kind, map[string]any{
		"request": request.ID, "kind": request.Kind, "subject": request.Subject, "evidence": entry,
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

// publish sends an event. After the first one of a request everybody can see that its holders know of it.
func (j *Journal) publish(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var event events.Event
	if err := json.Unmarshal(message.Content, &event); err != nil {
		return fmt.Errorf("event in the outbox: %w", err)
	}
	if err := j.bus.Publish(ctx, event); err != nil || event.Type != openedEvent {
		return err
	}
	var opened struct {
		Request wire.ID `json:"request"`
	}
	if err := event.Decode(&opened); err != nil {
		return err
	}
	return j.told(ctx, tx, opened.Request)
}
