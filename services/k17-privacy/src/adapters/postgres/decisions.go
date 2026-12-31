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

const insertDecision = `INSERT INTO data_request_decision (request, number, decision, holder, justification, at)
VALUES ($1, $2, $3, $4, $5, $6)`

// Eraser has objects erased on behalf of the person behind the call; objects.Objects does. The same key
// with the same objects does it once.
type Eraser interface {
	Erase(ctx context.Context, key string, request wire.ID, objects []wire.ID) error
}

// Decide carries out a decision about a request of an area. A repeated call gets the request as it stands
// now.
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
		if len(decision.Erase) > 0 {
			if err := r.Objects.Erase(ctx, eraseKey(id, request), id, decision.Erase); err != nil {
				return "", err
			}
		}
		if err := r.decided(ctx, tx, *found); err != nil {
			return "", err
		}
		return id, r.save(ctx, tx, *found)
	})
	if err != nil {
		return requests.Request{}, err
	}
	return r.Find(ctx, id)
}

// decided proves and keeps the last decision about a request, and tells when it has ended the request.
func (r *Requests) decided(ctx context.Context, tx pgx.Tx, request requests.Request) error {
	number := len(request.Decisions)
	last := request.Decisions[number-1]
	step := requests.Step{Change: requests.WasSettled, Holder: last.Holder, Reason: last.Justification}
	if request.Refused {
		step.Change = requests.WasRejected
	}
	entry, err := r.Journal.Changed(ctx, request, step)
	if err != nil {
		return err
	}
	sealed, err := r.seal(ctx, last.Justification, decisionPlace(request.ID, number))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertDecision, string(request.ID), number, string(last.Verdict), filled(last.Holder),
		sealed, last.At)
	if err != nil || !request.Refused {
		return err
	}
	return r.Journal.Ended(ctx, tx, request, entry)
}

// eraseKey names an order for K09. Whoever repeats a decision repeats the order, and another decision is
// another order.
func eraseKey(id wire.ID, request *server.Request) string {
	return string(wire.SHA256([]byte(string(id) + "/" + request.Header.Get("Idempotency-Key"))))
}

// decisionPlace is where the sealed justification of a decision belongs.
func decisionPlace(request wire.ID, number int) string {
	return fmt.Sprintf("data-request/%s/decision/%d", request, number)
}
