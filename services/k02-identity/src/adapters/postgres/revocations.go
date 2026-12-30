// The list of what was cut off (K02 LLD 6.4).

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	// margin is how far the list stays behind the clock: longer than a change may take from the
	// moment its time is taken until others can see it.
	margin = 3 * saveTime
	// listed is how long an entry stays in the list: the longest life of a token, the tolerated
	// difference of clocks, and the margin.
	listed = 5*time.Minute + 30*time.Second + margin
)

// Revocations reads the list.
type Revocations struct{ store *store.Store }

// NewRevocations returns the list in a database.
func NewRevocations(database *store.Store) *Revocations {
	return &Revocations{store: database}
}

// Since returns what was cut off since a time, and until when this is complete. What was recorded
// after that is in the answer as far as it is visible already, and will be there again next time.
func (r *Revocations) Since(ctx context.Context, since time.Time) ([]directory.CutOff, time.Time, error) {
	entries, until := []directory.CutOff{}, time.Time{}
	err := r.store.Read(ctx, func(tx pgx.Tx) error {
		// The first statement also fixes the state of the database that the second one sees.
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&until); err != nil {
			return err
		}
		if oldest := until.Add(-listed); since.Before(oldest) {
			since = oldest
		}
		rows, err := tx.Query(ctx,
			"SELECT kind, id, revoked_before FROM revocation WHERE recorded >= $1 ORDER BY recorded", since)
		if err != nil {
			return err
		}
		entries, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (directory.CutOff, error) {
			var entry directory.CutOff
			err := row.Scan(&entry.Kind, &entry.ID, &entry.RevokedBefore)
			return entry, err
		})
		return err
	})
	return entries, until.Add(-margin), err
}

// RevokedBefore implements callctx.Cutoffs for tokens that K02 itself is shown.
func (r *Revocations) RevokedBefore(ctx context.Context, kind, id string) (time.Time, error) {
	var cutOff time.Time
	err := r.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT revoked_before FROM revocation WHERE kind = $1 AND id = $2", kind, id).
			Scan(&cutOff)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return cutOff, err
}

// saveCutOff records a cut-off in the transaction of the change that causes it.
func saveCutOff(ctx context.Context, tx pgx.Tx, cut directory.CutOff) error {
	_, err := tx.Exec(ctx, `INSERT INTO revocation (kind, id, revoked_before) VALUES ($1, $2, $3)
ON CONFLICT (kind, id) DO UPDATE SET revoked_before = greatest(revocation.revoked_before, excluded.revoked_before),
  recorded = excluded.recorded`, cut.Kind, cut.ID, cut.RevokedBefore)
	return err
}
