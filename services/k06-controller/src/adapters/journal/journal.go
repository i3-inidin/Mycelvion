// Package journal writes into the evidence chain what happens to sessions (K06 LLD 2, evidence type
// k06.session). That one begins is there before it does; everything after it waits in the outbox of the
// unit's database, so that it cannot come apart from the change, whatever fails in between.
package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// kind is that of the messages in the outbox.
	kind = "entry"
	// name is what the health report calls them.
	name = "evidence of sessions"
	// about is the evidence type of everything that happens to a session.
	about = "k06.session"
)

// Journal writes entries. It implements postgres.Journal, cases.Proofs and cases.Answers.
type Journal struct {
	chain *evidence.Writer
	relay *outbox.Relay
}

// New returns the journal over the database of the unit.
func New(database *store.Store, chain *evidence.Writer, log *slog.Logger) *Journal {
	made := &Journal{chain: chain}
	made.relay = outbox.NewStep(database, log, kind, made.write)
	return made
}

// Attach sends what waits as long as the unit runs. The health report says when K13 does not take it.
func (j *Journal) Attach(base *unit.Base) {
	base.Health.AddNotice(name, j.relay.Waiting)
	base.Go(name, j.relay.Run)
}

// fields are those of an entry about a session.
type fields struct {
	Session   wire.ID        `json:"session"`
	Agent     wire.Pseudonym `json:"agent,omitzero"`
	Version   string         `json:"version,omitzero"`
	Mode      session.Mode   `json:"mode"`
	Change    session.Change `json:"change"`
	Isolation string         `json:"isolation,omitzero"`
	Flags     string         `json:"flags,omitzero"`
	Refused   marks.Mark     `json:"refused,omitzero"`
	EndReason session.Reason `json:"end_reason,omitzero"`
	Steps     *int           `json:"steps,omitzero"`
	Answer    wire.Hash      `json:"answer_hash,omitzero"`
}

// of returns the fields that every entry about a session has.
func of(changed *session.Session, change session.Change) fields {
	return fields{
		Session: changed.ID, Agent: changed.Agent, Version: changed.Version, Mode: changed.Mode, Change: change,
		Flags: changed.Marks.Entry(),
	}
}

// Started implements cases.Proofs. The same session has one such entry, also after a repeat.
func (j *Journal) Started(ctx context.Context, begins *session.Session) error {
	written := of(begins, session.Began)
	written.Isolation = begins.Room.Isolation
	return j.prove(ctx, begins, written)
}

// Answered implements cases.Answers. An agent answers once in a session, so a repeat is no second entry.
func (j *Journal) Answered(ctx context.Context, test *session.Session, answer wire.Hash) error {
	written := of(test, session.Answered)
	written.Answer = answer
	return j.prove(ctx, test, written)
}

// prove writes at once an entry that a session has only one time. It belongs to the run of the session and not
// to that of the call: when the session could not be kept afterwards, the same comes again with another call,
// and K13 takes a repeat only if its run is the same too.
func (j *Journal) prove(ctx context.Context, test *session.Session, written fields) error {
	call, _ := callctx.From(ctx)
	ctx, cancel := callctx.With(ctx, callctx.Call{
		Purpose: cases.Purpose, Run: test.Run, Trace: test.Trace, Deadline: call.Deadline,
	})
	defer cancel()
	_, err := j.chain.Write(ctx, evidence.Entry{
		Type: about, Key: string(test.ID) + "/" + string(written.Change), Fields: written,
	})
	return err
}

// Tell implements postgres.Journal.
func (j *Journal) Tell(ctx context.Context, tx pgx.Tx, changed *session.Session, fact session.Fact) error {
	if changed.Mode != session.Test {
		return errors.New("the events of a session that is no test are not built yet")
	}
	written := of(changed, fact.Change)
	switch fact.Change {
	case session.Began:
		// Its entry was there before the session has begun.
		return nil
	case session.Held:
		written.Refused = fact.Refused
	case session.Over:
		written.EndReason, written.Steps = changed.EndReason, &changed.Steps
	}
	return put(ctx, tx, changed, written)
}

// waiting is an entry in the outbox, with the run it belongs to.
type waiting struct {
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2).
	Version int            `json:"version"`
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Trace   callctx.Trace  `json:"trace"`
	Fields  jsontext.Value `json:"fields"`
}

// put adds an entry to the transaction of its change. One that does not match its type is an error here and
// undoes the change, because later it would only hold up all others.
func put(ctx context.Context, tx pgx.Tx, changed *session.Session, written fields) error {
	content, err := json.Marshal(written, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("fields of %s: %w", about, err)
	}
	declared, known := evidence.Types.EvidenceType(about)
	if !known {
		return fmt.Errorf("there is no evidence type %s", about)
	}
	if err = declared.CheckFields(content); err != nil {
		return fmt.Errorf("fields of %s: %w", about, err)
	}
	entry, err := json.Marshal(waiting{
		Version: declared.Version, Purpose: cases.Purpose, Run: changed.Run, Trace: changed.Trace, Fields: content,
	})
	if err != nil {
		return fmt.Errorf("entry about a session: %w", err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: kind, Content: entry})
}

// write writes an entry into the evidence chain. The identifier of the message is the key of the entry, so a
// repeat is no second entry.
func (j *Journal) write(ctx context.Context, _ pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	ctx, cancel := callctx.With(ctx, callctx.Call{Purpose: entry.Purpose, Run: entry.Run, Trace: entry.Trace})
	defer cancel()
	_, err := j.chain.Write(ctx, evidence.Entry{
		Type: about, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
	})
	return err
}
