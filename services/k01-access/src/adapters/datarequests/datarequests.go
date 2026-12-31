// Package datarequests is what K01 does with the requests of people that K17 sends (K01 LLD 5.2). What all
// components with personal data do in the same way is in libs/go-privacy.
package datarequests

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
)

// asItWas says why K01 corrects or leaves out nothing by itself.
const asItWas = "a session says when somebody has signed in and where they work, so there is nothing to correct"

// Kept is what K01 keeps about people; postgres.People does.
type Kept interface {
	// Named reports whether something names a person.
	Named(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
	// Export returns a page of what K01 has about a person: the records that follow another one, or the
	// first.
	Export(ctx context.Context, tx pgx.Tx, person wire.Pseudonym, after wire.ID) (personal.Page, error)
	// Erase takes everything away that names a person, and reports whether there was something.
	Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
}

// Requests are those that K17 has sent, in the database of the unit.
type Requests struct {
	holder   *privacy.Holder
	database *store.Store
	kept     Kept
}

// Follow lets the unit carry out the requests of people from now on.
func Follow(base *unit.Base, parts privacy.Parts, kept Kept) (*Requests, error) {
	made := duties{kept}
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

// duties has what K01 does for each kind of request.
type duties struct{ kept Kept }

// access offers K17 what names a person.
func (d duties) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	named, err := d.kept.Named(ctx, tx, task.Subject)
	if err != nil || !named {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase takes everything away at once. The evidence chain hears of every session that ends with it.
func (d duties) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	erased, err := d.kept.Erase(ctx, tx, task.Subject)
	if err != nil || !erased {
		return privacy.NothingHeld(), err
	}
	return privacy.Done(privacy.Proof{}), nil
}

// leave leaves the decision to the data protection officer.
func (d duties) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	named, err := d.kept.Named(ctx, tx, task.Subject)
	if err != nil || !named {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen(asItWas, privacy.Proof{}), nil
}
