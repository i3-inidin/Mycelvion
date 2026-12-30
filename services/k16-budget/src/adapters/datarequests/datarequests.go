// Package datarequests is what K16 does with the requests of people that K17 sends (K16 LLD 4.3). What
// all components with personal data do in the same way is in libs/go-privacy.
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
)

// measurements says why K16 does not correct or leave out a record by itself.
const measurements = "usage records are measurements of calls, not statements about the person"

// Records are what K16 keeps about people; postgres.Ledger does.
type Records interface {
	HasRecords(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
	Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error)
}

// Requests are those that K17 has sent, in the database of the unit.
type Requests struct {
	holder   *privacy.Holder
	database *store.Store
}

// Follow lets the unit carry out the requests of people from now on. After an erasure it looks again
// for what calls have left that still ran under the name of the person.
func Follow(base *unit.Base, parts privacy.Parts, kept Records, again time.Duration) (*Requests, error) {
	made := duties{kept, again}
	holder, err := privacy.Follow(base, parts, privacy.Duties{
		Access: made.access, Erasure: made.erase, Rectification: made.leave, Objection: made.leave,
	})
	if err != nil {
		return nil, err
	}
	return &Requests{holder, parts.Database}, nil
}

// Person returns whose data K17 may get with a request.
func (r *Requests) Person(ctx context.Context, request *server.Request) (person wire.Pseudonym, err error) {
	err = r.database.Read(ctx, func(tx pgx.Tx) error {
		person, err = r.holder.Person(ctx, tx, request)
		return err
	})
	return person, err
}

// duties has what K16 does for each kind of request.
type duties struct {
	kept  Records
	again time.Duration
}

// access offers the usage records of a person to K17.
func (d duties) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	found, err := d.kept.HasRecords(ctx, tx, task.Subject)
	if err != nil || !found {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase deletes everything about a person, and is done when it finds nothing any more.
func (d duties) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	found, err := d.kept.Erase(ctx, tx, task.Subject)
	if err != nil || !found {
		return privacy.NothingHeld(), err
	}
	return privacy.GoesOn(time.Now().Add(d.again), privacy.Proof{}), nil
}

// leave leaves the decision to the data protection officer.
func (d duties) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	found, err := d.kept.HasRecords(ctx, tx, task.Subject)
	if err != nil || !found {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen(measurements, privacy.Proof{}), nil
}
