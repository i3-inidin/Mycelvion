// What the ledger does not need any more (K19 LLD 7).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// tokensKept is how long a token stays after its end.
	tokensKept = 24 * time.Hour
	// revocationsKept is longer than an access token lives, so one from before a cut-off still finds it.
	revocationsKept = time.Hour
	// atOnce is how many rows go in one transaction: a revocation has to wait for it.
	atOnce = 1000

	oldTokens = `DELETE FROM token WHERE id IN (
  SELECT id FROM token WHERE expires < $1 ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED)`
	oldRevocations = `DELETE FROM revocation WHERE number IN (
  SELECT number FROM revocation WHERE taken < $1 ORDER BY taken LIMIT $2 FOR UPDATE SKIP LOCKED)`
)

// Clean deletes the tokens that have ended a day ago and the revocations from before the last hour. The
// evidence chain keeps what has happened.
func (l *Ledger) Clean(ctx context.Context) error {
	if err := l.drop(ctx, oldTokens, l.Now().Add(-tokensKept)); err != nil {
		return err
	}
	return l.drop(ctx, oldRevocations, l.Now().Add(-revocationsKept))
}

// drop deletes the rows from before a moment, some at once, until none is left.
func (l *Ledger) drop(ctx context.Context, statement string, before time.Time) error {
	for {
		var gone int64
		err := l.database.Write(ctx, func(tx pgx.Tx) error {
			// The ledger is locked before its tokens, here as everywhere, so nobody waits in a circle.
			if _, err := position(ctx, tx, sharePosition); err != nil {
				return err
			}
			deleted, err := tx.Exec(ctx, statement, before, atOnce)
			gone = deleted.RowsAffected()
			return err
		})
		if err != nil || gone < atOnce {
			return err
		}
	}
}
