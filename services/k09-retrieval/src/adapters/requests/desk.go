// Package requests carries out what people ask of K09 through K17: to hand over what it has about them, and
// to erase what belongs to them (K09 LLD 3.7). What every holder of personal data does towards K17 is in
// libs/go-privacy; here is what only K09 knows.
package requests

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
)

const (
	// step is how many objects an erasure takes at once.
	step = 100
	// proofs is how many entries of the evidence chain a confirmation names for an erasure. A second one for
	// the same request adds its own, and all of them have to fit.
	proofs = 50
)

// What the data protection officer and the person read. K09 never says that it has nothing or that all is
// done without saying where it could not look.
const (
	unsearched = "K09 has not looked for the person in objects of others: it knows only their pseudonym and no " +
		"name. Whoever knows such objects has them deleted in their source."
	erased = "K09 has no objects any more that belong to the person. Statements that they have written, answer " +
		"for or have reviewed stay under the pseudonym, which leads to nobody once K02 has erased the person. "
	corrected = "K09 has what the sources have. Whoever corrects or removes an object there changes it here as " +
		"well. Earlier versions stay for citations until the object is deleted. A statement is replaced or " +
		"rejected in K01. "
)

// Desk is where the requests of people are carried out.
type Desk struct {
	Records   *records.Database
	Deletions *deletion.Service
	Originals Originals
	Texts     Texts
	// Gate is closed during a halt, and as long as deletions are missing after a restore.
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

// access lets K17 fetch the records of the person with Export.
func (d *Desk) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	if err := d.closed(ctx); err != nil {
		return privacy.Answer{}, err
	}
	found, err := d.Records.Personal(d.Records.Within(ctx, tx), task.Subject, "", 1)
	if err != nil {
		return privacy.Answer{}, err
	}
	if len(found) == 0 {
		return privacy.NothingHeld().Noting(unsearched), nil
	}
	return privacy.HandsOver().Noting(unsearched), nil
}

// erase deletes the objects of the person, some at a time, each with its number, its proof and its events.
// In the end the controller decides about what K09 cannot look for.
func (d *Desk) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	if err := d.closed(ctx); err != nil {
		return privacy.Answer{}, err
	}
	ctx = d.Records.Within(ctx, tx)
	objects, err := d.Records.HoldOwned(ctx, task.Subject, step)
	if err != nil {
		return privacy.Answer{}, err
	}
	if len(objects) > 0 {
		cause := knowledge.Cause{Reason: knowledge.Erasure, Request: task.Request}
		_, err := d.Deletions.Delete(ctx, objects, cause)
		return privacy.GoesOn(time.Time{}, privacy.Proof{}), err
	}
	entries, err := d.Records.Proven(ctx, task.Request, proofs)
	return privacy.LeavesOpen(erased+unsearched, privacy.Proof{Evidence: entries}), err
}

// leave leaves the decision to the controller.
func (d *Desk) leave(context.Context, pgx.Tx, privacy.Task) (privacy.Answer, error) {
	return privacy.LeavesOpen(corrected+unsearched, privacy.Proof{}), nil
}

// closed returns why nothing may happen now. The request then waits.
func (d *Desk) closed(ctx context.Context) error {
	call, _ := callctx.From(ctx)
	if closed := d.Gate.Check(call); closed != nil {
		return closed
	}
	return nil
}
