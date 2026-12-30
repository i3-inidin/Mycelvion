// Revocations in the ledger (K19 LLD 5).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

const (
	// nextNumber locks the row of the ledger alone: every token under way is either in the ledger by then
	// or will find the revocation.
	nextNumber       = "UPDATE ledger SET number = number + 1 RETURNING number"
	insertRevocation = `INSERT INTO revocation (number, reach, before, reason, event, taken)
VALUES ($1, $2, $3, $4, nullif($5, '')::uuid, $6) ON CONFLICT (event) DO NOTHING`
	openRows = selectRow + `WHERE state = 'reserved' AND reaches @> ARRAY[$1] AND expires > $2
ORDER BY id FOR UPDATE`
	endRows = "UPDATE token SET state = $2, reason = $3 WHERE id = ANY ($1::text[]::uuid[])"

	leftRows = `SELECT id::text FROM token
WHERE expires > $1 AND state = 'invalid' AND has_left ORDER BY id`
)

// Revoke ends the open tokens that a revocation is about, and keeps it for requests under way. It
// returns how many tokens have ended. The same event has no effect a second time.
func (l *Ledger) Revoke(ctx context.Context, taken revocations.Revocation) (int, error) {
	var ended []wire.ID
	err := l.database.Write(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, nextNumber).Scan(&taken.Number); err != nil {
			return err
		}
		fresh, err := keep(ctx, tx, taken, l.Now())
		if err != nil || !fresh {
			return err
		}
		open, err := list(ctx, tx, openRows, taken.String(), l.Now())
		if err != nil {
			return err
		}
		for _, each := range open {
			if taken.Ends(each.Basis) {
				ended = append(ended, each.Claims.ID)
			}
		}
		if len(ended) == 0 {
			return nil
		}
		names := texts(ended, func(id wire.ID) string { return string(id) })
		if _, err := tx.Exec(ctx, endRows, names, string(ledger.Invalid), string(taken.Reason)); err != nil {
			return err
		}
		return l.journal.Revoked(ctx, tx, taken, ended)
	})
	if err != nil {
		return 0, err
	}
	return len(ended), nil
}

// Revoked returns the epoch and the tokens that were revoked and have not expired yet. Tokens that never
// left K19 are not among them.
func (l *Ledger) Revoked(ctx context.Context) (epoch int64, revoked []wire.ID, err error) {
	err = l.database.Read(ctx, func(tx pgx.Tx) error {
		at, err := position(ctx, tx, readPosition)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, leftRows, l.Now())
		if err != nil {
			return err
		}
		epoch = at.Epoch
		revoked, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return epoch, revoked, err
}

// keep writes a revocation. It reports false for an event that was there already.
func keep(ctx context.Context, tx pgx.Tx, taken revocations.Revocation, now time.Time) (bool, error) {
	var before *time.Time
	if !taken.Before.IsZero() {
		before = &taken.Before
	}
	stored, err := tx.Exec(ctx, insertRevocation, taken.Number, taken.String(), before,
		string(taken.Reason), string(taken.Event), now)
	return stored.RowsAffected() > 0, err
}
