// Package requests carries out what people ask of K05 through K17: to hand over their conversations, and to
// erase them (K05 LLD 3.3). What every holder of personal data does towards K17 is in libs/go-privacy; here is
// what only K05 knows.
package requests

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	// step is how many conversations an erasure takes at once. One entry in the evidence chain names them all,
	// and it has room for so many.
	step = 200
	// note is what the data protection officer reads when something has to be corrected, or when a person
	// objects.
	note = "A conversation shows what the person has asked and what the assistant has answered. " +
		"In K01 the person can delete it, and rate and correct its answers."
)

// Kept are the conversations; postgres.Store has them.
type Kept interface {
	Has(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
	Next(
		ctx context.Context, after wire.ID, whose func(ctx context.Context, tx pgx.Tx) (wire.Pseudonym, error),
	) (conversations.Export, error)
	Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym, most int) ([]endings.Ending, error)
}

// Proofs writes into the evidence chain; journal.Journal does.
type Proofs interface {
	Erased(ctx context.Context, request wire.ID, gone []endings.Ending) (wire.EvidenceRef, error)
}

// Desk is where the requests of people are carried out.
type Desk struct {
	Kept   Kept
	Proofs Proofs
	// Gate is closed during a halt, and as long as the unit does not know which conversations have ended.
	Gate server.Gate

	holder *privacy.Holder
}

// Open begins to follow the requests; call it once in Build.
func (d *Desk) Open(base *unit.Base, parts privacy.Parts) (err error) {
	d.holder, err = privacy.Follow(base, parts, privacy.Duties{
		Access: d.access, Erasure: d.erase, Rectification: d.leave, Objection: d.leave,
	})
	return err
}

// Export returns the next conversation of the person of an access request.
func (d *Desk) Export(ctx context.Context, request *server.Request) (conversations.Export, error) {
	after := wire.ID(request.Query.Get("after"))
	return d.Kept.Next(ctx, after, func(ctx context.Context, tx pgx.Tx) (wire.Pseudonym, error) {
		return d.holder.Person(ctx, tx, request)
	})
}

// access lets K17 fetch the conversations with Export.
func (d *Desk) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	return d.answer(ctx, tx, task, privacy.HandsOver())
}

// leave leaves the decision to the controller.
func (d *Desk) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	return d.answer(ctx, tx, task, privacy.LeavesOpen(note, privacy.Proof{}))
}

// answer gives an answer that is only right when there is a conversation of the person.
func (d *Desk) answer(
	ctx context.Context, tx pgx.Tx, task privacy.Task, answer privacy.Answer,
) (privacy.Answer, error) {
	if err := d.closed(ctx); err != nil {
		return privacy.Answer{}, err
	}
	has, err := d.Kept.Has(ctx, tx, task.Subject)
	if err != nil || !has {
		return privacy.NothingHeld(), err
	}
	return answer, nil
}

// erase deletes the conversations of the person, some at a time. The transaction ends after the entry in the
// evidence chain, so none goes without it.
func (d *Desk) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	if err := d.closed(ctx); err != nil {
		return privacy.Answer{}, err
	}
	gone, err := d.Kept.Erase(ctx, tx, task.Subject, step)
	if err != nil || len(gone) == 0 {
		return privacy.NothingHeld(), err
	}
	proof, err := d.Proofs.Erased(ctx, task.Request, gone)
	if err != nil {
		return privacy.Answer{}, err
	}
	return privacy.GoesOn(time.Time{}, privacy.Proof{Evidence: []wire.EvidenceRef{proof}}), nil
}

// closed returns why nothing may happen now. The request then waits.
func (d *Desk) closed(ctx context.Context) error {
	call, _ := callctx.From(ctx)
	if closed := d.Gate.Check(call); closed != nil {
		return closed
	}
	return nil
}
