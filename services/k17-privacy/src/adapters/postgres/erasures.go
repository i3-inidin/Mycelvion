// What a holder has confirmed about erasures, for its database that came back from a backup (K17 LLD 3.6).

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	// confirmedErasures goes by what the holder has confirmed and not by the state of its part, because K17 can
	// wait for a new round already. It leaves out what a legal hold has kept, and every request that the
	// controller has refused: the person goes on, and what they have made since is theirs.
	confirmedErasures = `SELECT id::text, subject, due, (confirmation->>'round')::integer
FROM data_request_part JOIN data_request ON id = request
WHERE component = $1 AND confirmed >= $2 AND confirmation->>'result' <> 'refused_legal_hold'
  AND kind = 'erasure' AND NOT rejected AND ($3 = '' OR id > nullif($3, '')::uuid)
ORDER BY id LIMIT $4`
	// stillWanted opens no sealed text, so a holder gets the answer without K18 too. Its second value says whether
	// the holder was asked.
	stillWanted = `SELECT NOT rejected, EXISTS
(SELECT FROM data_request_part WHERE request = id AND component = $2 AND round > 0) FROM data_request WHERE id = $1`
	saveRepetition = "UPDATE data_request_part SET repetition = $3 WHERE request = $1 AND component = $2"
)

// Erasures returns the erasures that a holder has confirmed since a time, from the one after the given ID on. The
// last value is where the next page starts; it is empty if there is none.
func (r *Requests) Erasures(
	ctx context.Context, component string, since time.Time, after wire.ID,
) (found []requests.Erased, next wire.ID, err error) {
	err = r.Database.Read(ctx, func(tx pgx.Tx) error {
		if err := r.Comparison.check(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, confirmedErasures, component, since, string(after), page+1)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (each requests.Erased, err error) {
			var due time.Time
			err = row.Scan(&each.Request, &each.Subject, &due, &each.Round)
			each.Due = wire.At(due)
			return each, err
		})
		return err
	})
	if err != nil || len(found) <= page {
		return found, "", err
	}
	return found[:page], found[page-1].Request, nil
}

// Wanted says whether a holder may still act on a request: not when the controller has refused it.
func (r *Requests) Wanted(ctx context.Context, id wire.ID, component string) (wanted bool, err error) {
	var asked bool
	err = r.Database.Read(ctx, func(tx pgx.Tx) error {
		if err := r.Comparison.check(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, stillWanted, string(id), component).Scan(&wanted, &asked)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, requests.ErrUnknown
	case err == nil && !asked:
		return false, requests.ErrHolder
	}
	return wanted, err
}

// repeated proves what a holder says about data that had come back, and returns the entry. Whoever says the same
// again gets the entry that there is.
func (r *Requests) repeated(
	ctx context.Context, tx pgx.Tx, request *requests.Request, component string, said requests.Confirmation,
) (wire.EvidenceRef, error) {
	part := request.Part(component)
	if !part.Repeat(said) {
		return part.Repetition.Evidence, nil
	}
	step := requests.Step{Change: requests.WasRepeated, Holder: component, Result: said.Result}
	entry, err := r.prove(ctx, request, step)
	if err != nil {
		return wire.EvidenceRef{}, err
	}
	part.Repetition.Evidence = entry
	if _, err := tx.Exec(ctx, saveRepetition, string(request.ID), component, part.Repetition); err != nil {
		return wire.EvidenceRef{}, err
	}
	return entry, r.save(ctx, tx, *request)
}
