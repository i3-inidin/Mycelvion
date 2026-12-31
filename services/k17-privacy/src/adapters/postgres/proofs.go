// The end of a data request: its entries in the evidence chain, and the package that proves them (K17 LLD
// 3.4).

package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/proof"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	insertProof = "INSERT INTO data_request_proof (request, archive) VALUES ($1, $2)"
	selectProof = "SELECT archive FROM data_request_proof WHERE request = $1"
)

// Maker makes the proof package of a finished request; proof.Maker does. It returns proof.ErrEarly as long
// as the evidence chain has no checkpoint over every entry.
type Maker interface {
	Make(ctx context.Context, request requests.Request, now time.Time) (proof.Package, error)
}

// prove writes the entry about a step of a request and adds it to those of the request.
func (r *Requests) prove(
	ctx context.Context, request *requests.Request, step requests.Step,
) (wire.EvidenceRef, error) {
	entry, err := r.Journal.Changed(ctx, *request, step)
	if err == nil {
		request.Entries = append(request.Entries, entry)
	}
	return entry, err
}

// finish ends the finished requests with their proof packages, and returns how many wait for theirs for too
// long. If K13 or K18 does not answer, it does not ask for the others.
func (r *Requests) finish(ctx context.Context, finished []*requests.Request) (unproven int, err error) {
	away := false
	for _, request := range finished {
		complete := false
		if !away {
			var failure error
			complete, failure = r.complete(ctx, request)
			stopped, known := problem.As(failure)
			away = known && stopped.Class == problem.Halted
			err = errors.Join(err, failure)
		}
		if !complete && request.Unproven(r.Now()) {
			unproven++
		}
	}
	return unproven, err
}

// complete makes the proof package of a request and ends the request. The package is made before the request
// is locked, because K13 and K18 have to answer for it. It says whether the request has ended.
func (r *Requests) complete(ctx context.Context, request *requests.Request) (done bool, err error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(privacy.Purpose))
	defer cancel()
	now := r.Now()
	made, err := r.Proofs.Make(ctx, *request, now)
	if errors.Is(err, proof.ErrEarly) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = r.Database.Write(ctx, func(tx pgx.Tx) error {
		found, err := r.lock(ctx, tx, lockFree, request.ID)
		if err != nil || found == nil || !found.Finished() || !slices.Equal(found.Entries, request.Entries) {
			return err
		}
		found.Complete(now)
		step := requests.Step{Change: requests.WasCompleted, Proof: made.Manifest}
		entry, err := r.prove(ctx, found, step)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insertProof, string(found.ID), made.Archive); err != nil {
			return err
		}
		if err := r.Journal.Ended(ctx, tx, *found, entry); err != nil {
			return err
		}
		done = true
		return r.save(ctx, tx, *found)
	})
	return done && err == nil, err
}

// Proof returns the proof package of a request, or requests.ErrState if there is none: the request has not
// ended yet, or the controller has refused it.
func (r *Requests) Proof(ctx context.Context, id wire.ID) (archive []byte, err error) {
	err = r.Database.Read(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, selectProof, string(id)).Scan(&archive)
		if errors.Is(err, pgx.ErrNoRows) {
			return requests.ErrState
		}
		return err
	})
	return archive, err
}
