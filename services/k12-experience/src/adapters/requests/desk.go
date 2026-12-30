// Package requests carries out what people ask of K12 through K17: to hand over what it has about them,
// and to erase it (K12 LLD 3.6). What every holder of personal data does towards K17 is in
// libs/go-privacy; here is what only K12 knows.
package requests

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/deletions"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/runs"
)

const (
	// step is how many run records an erasure takes at once. Each step has its own proof.
	step = 1000
	// page is how many run records K17 gets at once (contract k12.experience.v1).
	page = 500
	// note is what the data protection officer reads when something has to be corrected, or when a person
	// objects.
	note = "In K01 the person changes and deletes what is remembered for them. " +
		"Run records are measurements of runs, about which the controller decides."
)

// Hashes knows people by keyed hashes; pseudonyms.Hashes does.
type Hashes interface {
	Person(ctx context.Context, period people.Period, person wire.Pseudonym) (people.Hash, error)
}

// Proofs writes into the evidence chain; evidence.Writer does.
type Proofs interface {
	Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error)
}

// Seals opens what K12 has sealed; keys.Box does.
type Seals interface {
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Desk is where the requests of people are carried out.
type Desk struct {
	Hashes Hashes
	Proofs Proofs
	Seals  Seals

	database *store.Store
	holder   *privacy.Holder
}

// Open begins to follow the requests; call it once in Build.
func (d *Desk) Open(base *unit.Base, parts privacy.Parts) (err error) {
	d.database = parts.Database
	d.holder, err = privacy.Follow(base, parts, privacy.Duties{
		Access: d.access, Erasure: d.erase, Rectification: d.leave, Objection: d.leave,
	})
	return err
}

// access lets K17 fetch what there is with Export.
func (d *Desk) access(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	_, found, err := d.find(ctx, tx, task.Subject, 1)
	if err != nil || found.Nothing() {
		return privacy.NothingHeld(), err
	}
	return privacy.HandsOver(), nil
}

// erase takes what there is about the person, step by step, and proves each step before it counts.
func (d *Desk) erase(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	known, found, err := d.find(ctx, tx, task.Subject, step)
	if err != nil || found.Nothing() {
		return privacy.NothingHeld(), err
	}
	proof, err := d.Proofs.Write(ctx, deletions.Erased(task.Request, found.Records, found.Personal))
	if err != nil {
		return privacy.Answer{}, err
	}
	if err := postgres.Erase(ctx, tx, task.Subject, known, found); err != nil {
		return privacy.Answer{}, err
	}
	return privacy.GoesOn(time.Time{}, privacy.Proof{Evidence: []wire.EvidenceRef{proof}}), nil
}

// leave leaves the decision to the controller.
func (d *Desk) leave(ctx context.Context, tx pgx.Tx, task privacy.Task) (privacy.Answer, error) {
	_, found, err := d.find(ctx, tx, task.Subject, 1)
	if err != nil || found.Nothing() {
		return privacy.NothingHeld(), err
	}
	return privacy.LeavesOpen(note, privacy.Proof{}), nil
}

// Export returns the next page of what there is about the person of an access request.
func (d *Desk) Export(ctx context.Context, request *server.Request) (made runs.Export, err error) {
	err = d.database.Read(ctx, func(tx pgx.Tx) error {
		person, err := d.holder.Person(ctx, tx, request)
		if err != nil {
			return err
		}
		known, err := d.known(ctx, tx, person)
		if err != nil {
			return err
		}
		made.Records, err = postgres.Records(ctx, tx, known, request.Query.Get("after"), page+1)
		if err != nil {
			return err
		}
		made.Entries, err = postgres.Entries(ctx, tx, person)
		return err
	})
	if err != nil {
		return made, err
	}
	if len(made.Records) > page {
		made.Records = made.Records[:page]
		made.Next = made.Records[page-1].ID
	}
	for _, each := range made.Records {
		if each.Words == nil {
			continue
		}
		words, err := d.Seals.Open(ctx, *each.Words, runs.CorrectionOf(each.ID))
		if err != nil {
			return made, err
		}
		each.Feedback.Correction = string(words)
	}
	return made, nil
}

// find returns what there is about a person, with the hashes under which it is found.
func (d *Desk) find(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, most int,
) (people.Known, postgres.Found, error) {
	known, err := d.known(ctx, tx, person)
	if err != nil {
		return nil, postgres.Found{}, err
	}
	found, err := postgres.Find(ctx, tx, person, known, most)
	return known, found, err
}

// known returns the hash of a person in every period.
func (d *Desk) known(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (people.Known, error) {
	periods, err := postgres.Periods(ctx, tx)
	if err != nil {
		return nil, err
	}
	known := people.Known{}
	for _, period := range periods {
		if known[period], err = d.Hashes.Person(ctx, period, person); err != nil {
			return nil, err
		}
	}
	return known, nil
}
