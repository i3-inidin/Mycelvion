// Epochs of the ledger (K19 LLD 6).

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/epochs"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

const (
	statesOf     = "SELECT id::text, state FROM token WHERE id = ANY ($1::text[]::uuid[])"
	lockPosition = readPosition + " FOR UPDATE"
	movePosition = "UPDATE ledger SET epoch = $1, number = $2, chain = $3"

	markUsed = `UPDATE token SET state = 'consumed', reason = '', has_left = true
WHERE state = 'reserved' AND id = ANY ($1::text[]::uuid[])`
	// endAll also ends tokens that have expired, so that none of them holds its attempt open.
	endAll = `WITH ended AS (
  UPDATE token SET state = 'invalid', reason = 'restore' WHERE state = 'reserved' RETURNING id, expires
)
SELECT id::text FROM ended WHERE expires > $1`
	// insertLost takes in tokens with what the evidence chain says about them.
	insertLost = `INSERT INTO token (id, plan, step, attempt, state, reason, has_left, expires, claims, reaches, seen)
SELECT jti, plan, step, attempt, state, reason, has_left, expires,
  json_build_object('jti', jti, 'stp', json_build_object('pln', plan, 'n', step, 'att', attempt),
    'epoch', epoch, 'exp', extract(epoch FROM expires)::bigint), '{}', 0
FROM json_to_recordset($1) AS (jti uuid, plan uuid, step integer, attempt integer, epoch bigint,
  expires timestamptz, state text, reason text, has_left boolean)`
)

// States implements epochs.Ledger.
func (l *Ledger) States(ctx context.Context, ids []wire.ID) (map[wire.ID]ledger.State, error) {
	known := make(map[wire.ID]ledger.State, len(ids))
	err := l.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statesOf, texts(ids, plain))
		if err != nil {
			return err
		}
		var id wire.ID
		var state ledger.State
		_, err = pgx.ForEachRow(rows, []any{&id, &state}, func() error {
			known[id] = state
			return nil
		})
		return err
	})
	return known, err
}

// Begin implements epochs.Ledger.
func (l *Ledger) Begin(ctx context.Context, lost epochs.Loss, event wire.ID) (settled bool, err error) {
	err = l.database.Write(ctx, func(tx pgx.Tx) error {
		at, err := position(ctx, tx, lockPosition)
		if settled = err == nil && at.Epoch == lost.Compared; !settled {
			return err
		}
		now := l.Now()
		begun := revocations.Revocation{
			Reach: revocations.Reach{Scope: revocations.Installation}, Reason: revocations.Restore,
			// Revocations can be lost too, so no access token from before counts any more.
			Before: now.Truncate(time.Second), Event: event,
			Number: max(at.Number, lost.Revision) + 1, Epoch: ledger.NextEpoch(at.Epoch, lost.Epoch, now),
		}
		fresh, err := keep(ctx, tx, begun, now)
		if err == nil && !fresh && lost.Needed {
			// The event has begun an epoch already, but something was lost since then.
			begun.Event = ""
			fresh, err = keep(ctx, tx, begun, now)
		}
		if err != nil || !fresh {
			return err
		}
		if _, err := tx.Exec(ctx, movePosition, begun.Epoch, begun.Number, lost.Chain); err != nil {
			return err
		}
		ended, err := replace(ctx, tx, lost, now)
		if err != nil {
			return err
		}
		return l.journal.Revoked(ctx, tx, begun, ended)
	})
	return settled && err == nil, err
}

// replace brings the tokens to the state in which nothing from before an epoch can be used: those that were
// used are used, all others are over, and lost ones are there again. It returns those that were open.
func replace(ctx context.Context, tx pgx.Tx, lost epochs.Loss, now time.Time) ([]wire.ID, error) {
	if _, err := tx.Exec(ctx, markUsed, texts(lost.Used, plain)); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, endAll, now)
	if err != nil {
		return nil, err
	}
	ended, err := pgx.CollectRows(rows, pgx.RowTo[wire.ID])
	if err != nil {
		return nil, err
	}
	missing := lost.Tokens()
	for _, each := range missing {
		if each.State == ledger.Invalid && now.Before(each.Expires.Time) {
			ended = append(ended, each.ID)
		}
	}
	records, err := json.Marshal(missing)
	if err != nil {
		return nil, fmt.Errorf("lost tokens for the ledger: %w", err)
	}
	_, err = tx.Exec(ctx, insertLost, records)
	return ended, err
}

// plain returns an identifier as text.
func plain(id wire.ID) string { return string(id) }
