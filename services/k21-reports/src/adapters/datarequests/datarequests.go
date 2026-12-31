// Package datarequests is what K21 does with the requests of people that K17 sends (K21 LLD 2.5). What all
// components with personal data do in the same way is in libs/go-privacy.
package datarequests

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/personal"
)

const (
	// asWritten says why K21 corrects or leaves out nothing by itself.
	asWritten = "reports and notes stay as they were written; who answers for an agent or a tool comes from K02 and K04"
	// shortly is the time until the next step when something names the person that could not be taken yet.
	shortly = 5 * time.Second
)

// Kept is what K21 keeps about people; postgres.People does.
type Kept interface {
	// Named reports whether something names a person. Left also looks at what waits to be sent.
	Named(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
	Left(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
	// Export returns a page of what names a person: the records that follow another one, or the first.
	Export(ctx context.Context, tx pgx.Tx, person wire.Pseudonym, after wire.ID) (personal.Page, error)
	// Erase takes a person out of what names them, as far as one step goes.
	Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (personal.Erased, error)
}

// Proofs writes into the evidence chain what has been erased for a request; journal.Journal does.
type Proofs interface {
	Erased(ctx context.Context, request wire.ID, erased personal.Erased) (wire.EvidenceRef, error)
}

// Requests are those that K17 has sent, in the database of the unit.
type Requests struct {
	holder   *privacy.Holder
	database *store.Store
	kept     Kept
}

// Follow lets the unit carry out the requests of people from now on.
func Follow(base *unit.Base, parts privacy.Parts, kept Kept, proofs Proofs) (*Requests, error) {
	made := duties{kept, proofs}
	holder, err := privacy.Follow(base, parts, privacy.Duties{
		Access: made.access, Erasure: made.erase, Rectification: made.leave, Objection: made.leave,
	})
	if err != nil {
		return nil, err
	}
	return &Requests{holder, parts.Database, kept}, nil
}

// Export implements api.Requests.
func (r *Requests) Export(ctx context.Context, request *server.Request) (page personal.Page, err error) {
	err = r.database.Read(ctx, func(tx pgx.Tx) error {
		person, err := r.holder.Person(ctx, tx, request)
		if err != nil {
			return err
		}
		page, err = r.kept.Export(ctx, tx, person, wire.ID(request.Query.Get("after")))
		return err
	})
	return page, err
}

// duties has what K21 does for each kind of request.
type duties struct {
	kept   Kept
	proofs Proofs
}

// access offers K17 what names a person.
func (d duties) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	named, err := d.kept.Named(ctx, tx, task.Subject)
	if err != nil || !named {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase takes the person out of what names them, step by step, each with its proof. It ends when nothing
// names them any more, also no message that waits.
func (d duties) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	erased, err := d.kept.Erase(ctx, tx, task.Subject)
	if err != nil {
		return privacy.Answer{}, err
	}
	if !erased.Nothing() {
		proof, err := d.proofs.Erased(ctx, task.Request, erased)
		return privacy.GoesOn(time.Time{}, privacy.Proof{Evidence: []wire.EvidenceRef{proof}}), err
	}
	left, err := d.kept.Left(ctx, tx, task.Subject)
	if err != nil || !left {
		return privacy.NothingHeld(), err
	}
	return privacy.GoesOn(time.Now().Add(shortly), privacy.Proof{}), nil
}

// leave leaves the decision to the data protection officer.
func (d duties) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	named, err := d.kept.Named(ctx, tx, task.Subject)
	if err != nil || !named {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen(asWritten, privacy.Proof{}), nil
}
