// Entries of the evidence chain that wait in the outbox, and what follows from them.

package journal

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/referral"
)

// The evidence types that this package writes.
const (
	attemptEnded     = "t.step"
	referralAnswered = "h.approval"
	actionExecuted   = "h.execution"
	ruleChanged      = "k11.rule-document"
)

// waiting is an entry in the outbox, with the run it belongs to.
type waiting struct {
	Type string `json:"type"`
	// Version is that of the type when the entry was made; it is sent with the same one (K13 LLD 2.2).
	Version int            `json:"version"`
	Purpose string         `json:"purpose"`
	Run     wire.ID        `json:"run"`
	Fields  jsontext.Value `json:"fields"`
	// Ends is the attempt whose end the entry proves, if it proves one.
	Ends *attempt `json:"ends,omitzero"`
	// Settles is the execution whose outcome the entry proves, if it proves one.
	Settles wire.ID `json:"settles,omitzero"`
	// Enacts is the version of a rule that the entry brings into force, if it does.
	Enacts *edition `json:"enacts,omitzero"`
	// Tells is an event that cites the entry, so it follows it.
	Tells *telling `json:"tells,omitzero"`
}

// attempt is a declaration.Attempt with the names of its members in the outbox.
type attempt struct {
	Plan   wire.ID `json:"plan"`
	Step   int     `json:"step"`
	Number int     `json:"number"`
}

// telling is an event without the entry that it cites.
type telling struct {
	Kind string         `json:"kind"`
	Data map[string]any `json:"data"`
}

// Undecided proves that a referral has ended without a decision.
func (j *Journal) Undecided(ctx context.Context, tx pgx.Tx, about referral.Referral) error {
	return j.prove(ctx, tx, waiting{Type: referralAnswered, Purpose: about.Bound.Purpose, Run: about.Run},
		map[string]any{"referral": about.ID, "declaration": about.Declaration, "result": about.State})
}

// Ended proves how the attempt of a declaration has ended.
func (j *Journal) Ended(
	ctx context.Context, tx pgx.Tx, last declaration.Declaration, ended declaration.End,
) error {
	return j.end(ctx, tx, last, endOf(last, ended))
}

// endOf returns the fields of the entry about the end of an attempt.
func endOf(last declaration.Declaration, ended declaration.End) map[string]any {
	said := map[string]any{
		"plan": last.Attempt.Plan, "step": last.Attempt.Step, "attempt": last.Attempt.Number,
		"jti": last.StepToken, "result": ended.Result,
	}
	if ended.Reason != "" {
		said["reason"] = ended.Reason
	}
	if ended.Repeatable {
		said["idempotent"] = true
	}
	return said
}

// end adds the entry about the end of an attempt to the transaction.
func (j *Journal) end(ctx context.Context, tx pgx.Tx, last declaration.Declaration, said map[string]any) error {
	at := attempt(last.Attempt)
	return j.prove(ctx, tx, waiting{Type: attemptEnded, Purpose: last.Purpose, Run: last.Run, Ends: &at}, said)
}

// Prove brings everything into the evidence chain that waits for it now.
func (j *Journal) Prove(ctx context.Context) error { return j.entries.Flush(ctx) }

// prove adds an entry to the transaction of its change, checked for the same reason as an event.
func (j *Journal) prove(ctx context.Context, tx pgx.Tx, entry waiting, said map[string]any) (err error) {
	if entry.Fields, err = json.Marshal(said, json.Deterministic(true)); err != nil {
		return fmt.Errorf("fields of %s: %w", entry.Type, err)
	}
	declared, known := evidence.Types.EvidenceType(entry.Type)
	if !known {
		return fmt.Errorf("there is no evidence type %s", entry.Type)
	}
	if err := declared.CheckFields(entry.Fields); err != nil {
		return fmt.Errorf("fields of %s: %w", entry.Type, err)
	}
	entry.Version = declared.Version
	if follows := entry.Tells; follows != nil {
		if _, err := j.to.Bus.New(wire.NewID(), follows.Kind, follows.Data); err != nil {
			return err
		}
	}
	content, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("entry %s: %w", entry.Type, err)
	}
	return outbox.Put(ctx, tx, outbox.Message{ID: wire.NewID(), Kind: entryKind, Content: content})
}

// write sends an entry to the evidence chain, in the run it belongs to and on K11's own account. The
// identifier of the message is the key of the entry, so a repeat is no second entry.
func (j *Journal) write(ctx context.Context, tx pgx.Tx, message outbox.Message) error {
	var entry waiting
	if err := json.Unmarshal(message.Content, &entry); err != nil {
		return fmt.Errorf("entry in the outbox: %w", err)
	}
	inRun, cancel := within(ctx, entry.Purpose, entry.Run)
	defer cancel()
	written, err := j.to.Chain.Write(inRun, evidence.Entry{
		Type: entry.Type, Version: entry.Version, Key: string(message.ID), Fields: entry.Fields,
	})
	if err != nil {
		return err
	}
	if err := j.note(ctx, tx, entry, written); err != nil || entry.Tells == nil {
		return err
	}
	entry.Tells.Data["evidence"] = written
	return j.tell(ctx, tx, entry.Tells.Kind, entry.Tells.Data)
}

// note lets Notes keep an entry with what it proves.
func (j *Journal) note(ctx context.Context, tx pgx.Tx, about waiting, written wire.EvidenceRef) error {
	switch {
	case about.Ends != nil:
		return j.to.Notes.End(ctx, tx, declaration.Attempt(*about.Ends), written)
	case about.Settles != "":
		return j.to.Notes.Outcome(ctx, tx, about.Settles, written)
	case about.Enacts != nil:
		return j.to.Notes.Rule(ctx, tx, about.Enacts.Rule, about.Enacts.Version, written)
	}
	return nil
}

// within returns a context in which K11 calls others on its own account, in the run that a message belongs to.
func within(ctx context.Context, purpose string, run wire.ID) (context.Context, context.CancelFunc) {
	call := callctx.NewCall(purpose)
	call.Run = run
	return callctx.With(ctx, call)
}
