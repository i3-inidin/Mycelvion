// What there is to do without being asked.

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
)

const (
	readPosition = "SELECT compared FROM comparison"
	movePosition = "UPDATE comparison SET compared = greatest(compared, $1)"
	overAt       = `SELECT DISTINCT owner, name FROM secret_version
WHERE state = 'overlap' AND readable_until <= $1 ORDER BY owner, name`
	expiringBefore = `SELECT owner, name, version, expires FROM secret_version
WHERE state = 'current' AND expires <= $1 ORDER BY expires, owner, name`
)

// Compared implements secrets.Agenda.
func (r *Records) Compared(ctx context.Context) (time.Time, error) {
	var compared time.Time
	err := r.store.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, readPosition).Scan(&compared) })
	return compared, err
}

// Move implements secrets.Agenda. Another instance can have come further already.
func (r *Records) Move(ctx context.Context, to time.Time) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		moved, err := tx.Exec(ctx, movePosition, to)
		if err == nil && moved.RowsAffected() != 1 {
			err = errors.New("the comparison has no position")
		}
		return err
	})
}

// Over implements secrets.Agenda.
func (r *Records) Over(ctx context.Context, at time.Time) ([]secrets.Secret, error) {
	return collect(ctx, r, overAt, at, func(row pgx.CollectableRow) (secrets.Secret, error) {
		var found secrets.Secret
		err := row.Scan(&found.Owner, &found.Name)
		return found, err
	})
}

// Expiring implements secrets.Agenda.
func (r *Records) Expiring(ctx context.Context, before time.Time) ([]secrets.Expiry, error) {
	return collect(ctx, r, expiringBefore, before, func(row pgx.CollectableRow) (secrets.Expiry, error) {
		var found secrets.Expiry
		err := row.Scan(&found.Owner, &found.Name, &found.Version, &found.At)
		return found, err
	})
}

// collect reads the rows of a statement about one point in time.
func collect[T any](
	ctx context.Context, from *Records, statement string, at time.Time, read pgx.RowToFunc[T],
) ([]T, error) {
	var found []T
	err := from.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, at)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, read)
		return err
	})
	return found, err
}
