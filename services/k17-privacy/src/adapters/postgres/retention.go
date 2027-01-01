// What K17 itself keeps about people has an end too (K17 LLD 2).

package postgres

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// protected has everybody whom a hold in force names, whatever holders it is for: what has happened with
	// the data of a person belongs to their case.
	protected = "SELECT person FROM legal_hold_person JOIN legal_hold ON id = hold WHERE " + inForce

	// The parts, the decisions, the keys and the proof package of a request go with it.
	deleteRequests = "DELETE FROM data_request WHERE ended < $1 AND subject NOT IN (" + protected + ")"

	// The last step of a hold that is over is its end.
	deleteHolds = `DELETE FROM legal_hold AS done WHERE state IN ('released', 'rejected')
AND (SELECT max(at) FROM legal_hold_step WHERE hold = done.id) < $1
AND NOT EXISTS (SELECT 1 FROM legal_hold_person WHERE hold = done.id AND person IN (` + protected + "))"
)

// Retention deletes requests and legal holds that have been over for long enough.
type Retention struct {
	Records
	// Keep is how long they stay after their end.
	Keep time.Duration
	Log  *slog.Logger
}

// Delete deletes what is due and says in the log how much it was.
func (r *Retention) Delete(ctx context.Context) (notice string, err error) {
	var requests, holds int64
	limit := r.Now().Add(-r.Keep)
	err = r.Database.Write(ctx, func(tx pgx.Tx) error {
		if err := r.Comparison.checkHolds(ctx, tx); err != nil {
			return err
		}
		gone, err := tx.Exec(ctx, deleteRequests, limit)
		if err != nil {
			return err
		}
		requests = gone.RowsAffected()
		gone, err = tx.Exec(ctx, deleteHolds, limit)
		holds = gone.RowsAffected()
		return err
	})
	if err == nil && requests+holds > 0 {
		r.Log.Info("deleted at the end of retention", "requests", requests, "holds", holds)
	}
	return "", err
}
