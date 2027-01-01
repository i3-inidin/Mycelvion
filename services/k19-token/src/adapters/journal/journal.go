// Package journal proves in the evidence chain what becomes of tokens, and tells their verifiers which
// ones have ended (K19 LLD 4 and 5.2). Entries and events wait in the outbox of the unit's database, so
// they cannot come apart from the change, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

// The kinds of messages in the outbox. They do not wait for each other: verifiers hear of a revocation
// also while K13 takes nothing.
const (
	entryKind = "entry"
	eventKind = "event"
)

// The evidence types of what becomes of a token after its issue.
const (
	useEntry = "h.token.consumed"
	endEntry = "h.token.revoked"
)

// most is how many tokens one event can name (contract k19.events.v1).
const most = 1000

// Journal writes entries and events into the outbox and sends them. It implements postgres.Journal.
type Journal struct {
	chain   *evidence.Writer
	bus     *events.Bus
	entries *outbox.Relay
	events  *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain *evidence.Writer, bus *events.Bus, log *slog.Logger) *Journal {
	made := &Journal{chain: chain, bus: bus}
	made.entries = outbox.NewStep(database, log, entryKind, made.write)
	made.events = outbox.NewStep(database, log, eventKind, made.publish)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when something waits because
// K13 or the event transport does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice("evidence of tokens", j.entries.Waiting)
	base.Health.AddNotice("events of tokens", j.events.Waiting)
	base.Go("evidence of tokens", j.entries.Run)
	base.Go("events of tokens", j.events.Run)
}

// Settle returns nil as soon as K13 has confirmed every entry so far (LLD 4). After an error the entries
// wait and follow later.
func (j *Journal) Settle(ctx context.Context) error { return j.entries.Flush(ctx) }

// Used proves that a token was used up.
func (j *Journal) Used(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	return j.prove(ctx, tx, useEntry, map[string]any{"jti": token.Claims.ID, "result": ledger.Consumed})
}

// Replaced proves the end of a token that never left K19. No verifier has to know.
func (j *Journal) Replaced(ctx context.Context, tx pgx.Tx, token ledger.Token) error {
	return j.prove(ctx, tx, endEntry, map[string]any{
		"jti": token.Claims.ID, "scope": revocations.Token, "reason": revocations.Replaced, "count": 1,
	})
}

// Revoked proves a revocation, and tells the verifiers which tokens it has ended. A new epoch ends all of
// them, so it names none.
func (j *Journal) Revoked(ctx context.Context, tx pgx.Tx, by revocations.Revocation, ended []wire.ID) error {
	proof := describe(by, len(ended))
	proof["revision"] = by.Number
	switch {
	case by.Epoch != 0:
		proof["epoch"] = by.Epoch
	case by.Scope == revocations.Token:
		proof["jti"] = by.Target
	}
	if err := j.prove(ctx, tx, endEntry, proof); err != nil {
		return err
	}
	switch {
	case by.Epoch != 0:
		return j.tell(ctx, tx, "k19.epoch.changed", map[string]any{"epoch": by.Epoch})
	case by.Scope == revocations.Token:
		return j.tell(ctx, tx, "k19.token.revoked", map[string]any{"jti": by.Target, "reason": by.Reason})
	default:
		return j.name(ctx, tx, by, ended)
	}
}

// name tells the verifiers which tokens a revocation has ended, in as many events as that takes.
func (j *Journal) name(ctx context.Context, tx pgx.Tx, by revocations.Revocation, ended []wire.ID) error {
	for named := range slices.Chunk(ended, most) {
		event := describe(by, len(named))
		event["tokens"] = named
		if err := j.tell(ctx, tx, "k19.tokens.revoked", event); err != nil {
			return err
		}
	}
	return nil
}

// unnamed are the scopes whose target neither entry nor event names. The installation has none, a token
// stands under jti, and a person is named by K02 in its own entry.
var unnamed = []revocations.Scope{revocations.Installation, revocations.Token, revocations.Principal}

// describe returns what entry and event say alike about a revocation.
func describe(by revocations.Revocation, count int) map[string]any {
	said := map[string]any{"scope": by.Scope, "reason": by.Reason, "count": count}
	if !slices.Contains(unnamed, by.Scope) {
		said["target"] = by.Target
	}
	return said
}

// tell adds an event to the transaction of its change. One that does not match the contract is an
// error here and undoes the change, because later it would only hold up all others.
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

// waiting is an entry in the outbox, with the run it belongs to.
type waiting struct {
	Type string `json:"type"`
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2).
	Version int            `json:"version"`
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Trace   callctx.Trace  `json:"trace"`
	Fields  jsontext.Value `json:"fields"`
}

// prove adds an entry to the transaction of its change, checked for the same reason as an event.
func (j *Journal) prove(ctx context.Context, tx pgx.Tx, kind string, said map[string]any) error {
	call, inRun := callctx.From(ctx)
	if !inRun {
		return errors.New("an entry about a token belongs to a run")
	}
	fields, err := json.Marshal(said, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("fields of %s: %w", kind, err)
	}
	declared, known := evidence.Types.EvidenceType(kind)
	if !known {
		return fmt.Errorf("there is no evidence type %s", kind)
	}
	if err := declared.CheckFields(fields); err != nil {
		return fmt.Errorf("fields of %s: %w", kind, err)
	}
	content, err := json.Marshal(waiting{
		Type: kind, Version: declared.Version, Purpose: call.Purpose, Run: call.Run, Trace: call.Trace,
		Fields: fields,
	})
	if err != nil {
		return fmt.Errorf("entry %s: %w", kind, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// write sends an entry to the evidence chain, on K19's own account. The identifier of the message is
// the key of the entry, so a repeat is no second entry.
func (j *Journal) write(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	ctx, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	_, err := j.chain.Write(ctx, evidence.Entry{
		Type: entry.Type, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
	})
	return err
}
