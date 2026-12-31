// What people have asked for in this minute.

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/limit"
)

// The statements about counts. A request that began in the last minute and comes late counts for this one.
const (
	addCount = `INSERT INTO counted AS known (person, client, kind, minute, amount)
VALUES ($1, $2, $3, date_trunc('minute', now()), 1)
ON CONFLICT (person, client, kind) DO UPDATE SET
  amount = CASE WHEN known.minute >= excluded.minute THEN known.amount + 1 ELSE 1 END,
  minute = greatest(known.minute, excluded.minute)
RETURNING amount, extract(epoch FROM minute + interval '1 minute' - now())::float8`
	forgetCounts = "DELETE FROM counted WHERE minute < date_trunc('minute', now())"
)

// Counts implements limit.Counter.
type Counts struct{ store *store.Store }

// NewCounts returns the counts in a database.
func NewCounts(database *store.Store) *Counts {
	return &Counts{store: database}
}

// Add implements limit.Counter.
func (c *Counts) Add(ctx context.Context, who limit.Who, kind limit.Kind) (int, time.Duration, error) {
	var count int
	var left float64
	err := c.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, addCount, string(who.Person), string(who.Client), string(kind)).Scan(&count, &left)
	})
	return count, time.Duration(left * float64(time.Second)), err
}

// Forget implements limit.Counter.
func (c *Counts) Forget(ctx context.Context) error {
	return c.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, forgetCounts)
		return err
	})
}
