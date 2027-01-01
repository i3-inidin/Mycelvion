// Decisions of the controller about data requests.

package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	insertDecision = `INSERT INTO data_request_decision (request, number, decision, holder, justification, at)
VALUES ($1, $2, $3, $4, $5, $6)`

	heldAmong = `SELECT DISTINCT person FROM legal_hold JOIN legal_hold_person ON hold = id
WHERE person = ANY($1::text[]) AND $2 = ANY(holders) AND ` + inForce
)

// Eraser has objects erased on behalf of the person behind the call; objects.Objects does.
type Eraser interface {
	// Concerned returns for each object that is there the people to whom something belongs that goes with it.
	Concerned(ctx context.Context, objects []wire.ID) (map[wire.ID][]wire.Pseudonym, error)
	// Erase erases objects for a request. The entry about the decision is in the evidence chain by then.
	Erase(ctx context.Context, request wire.ID, decision wire.EvidenceRef, objects []wire.ID) error
}

// Decide carries out a decision about a request of an area. A repeated call gets the request as it stands
// now. The decision is proven before anything is erased, and the erasure is the last step before the
// decision is kept. If that fails, whoever repeats the decision gets another entry, and K09 answers for what it
// has erased already. What K09 has only proven until then it still erases at its next start (K17 LLD 3.3, L17-16).
func (r *Requests) Decide(
	ctx context.Context, request *server.Request, area wire.Area, id wire.ID, decision requests.Decision,
) (requests.Request, error) {
	id, err := r.change(ctx, request, func(tx pgx.Tx) (wire.ID, error) {
		found, err := r.lock(ctx, tx, lockRequest, id)
		if err != nil {
			return "", err
		}
		if found == nil || found.Area != area {
			return "", requests.ErrUnknown
		}
		if err := found.Decide(decision, r.Now()); err != nil {
			return "", err
		}
		erase := found.Decisions[len(found.Decisions)-1].Erase
		if len(erase) > 0 {
			if err := r.free(ctx, tx, found, erase); err != nil {
				return "", err
			}
		}
		entry, err := r.decided(ctx, tx, found)
		if err != nil {
			return "", err
		}
		if err := r.save(ctx, tx, *found); err != nil || len(erase) == 0 {
			return id, err
		}
		return id, r.Objects.Erase(ctx, id, entry, erase)
	})
	if err != nil {
		return requests.Request{}, err
	}
	return r.Find(ctx, id)
}

// free returns an error if a legal hold that names K09 keeps one of the objects. The answer is good for this
// one decision (K17 LLD 3.1).
func (r *Requests) free(ctx context.Context, tx pgx.Tx, request *requests.Request, objects []wire.ID) error {
	belongings, err := r.Objects.Concerned(ctx, objects)
	if err != nil {
		return err
	}
	if err := r.Comparison.checkHolds(ctx, tx); err != nil {
		return err
	}
	rows, _ := tx.Query(ctx, heldAmong, texts(request.Concerned(belongings)), requests.Eraser)
	held, err := pgx.CollectRows(rows, pgx.RowTo[wire.Pseudonym])
	if err != nil {
		return err
	}
	return request.Free(belongings, held)
}

// decided proves and keeps the last decision about a request, and tells when it has ended the request. It
// returns the entry.
func (r *Requests) decided(
	ctx context.Context, tx pgx.Tx, request *requests.Request,
) (entry wire.EvidenceRef, err error) {
	number := len(request.Decisions)
	last := request.Decisions[number-1]
	step := requests.Step{
		Change: requests.WasSettled, Holder: last.Holder, Reason: last.Justification, Erase: last.Erase,
	}
	if request.Refused {
		step.Change = requests.WasRejected
	}
	if entry, err = r.prove(ctx, request, step); err != nil {
		return entry, err
	}
	sealed, err := r.seal(ctx, last.Justification, decisionPlace(request.ID, number))
	if err != nil {
		return entry, err
	}
	_, err = tx.Exec(ctx, insertDecision, string(request.ID), number, string(last.Verdict), filled(last.Holder),
		sealed, last.At)
	if err != nil || !request.Refused {
		return entry, err
	}
	return entry, r.Journal.Ended(ctx, tx, *request, entry)
}

// decisionPlace is where the sealed justification of a decision belongs.
func decisionPlace(request wire.ID, number int) string {
	return fmt.Sprintf("data-request/%s/decision/%d", request, number)
}
