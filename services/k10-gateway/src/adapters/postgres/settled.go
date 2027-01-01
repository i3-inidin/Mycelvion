// Until when every call to a model has its end in the evidence chain (K10 LLD 3.6).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
)

const (
	selectSettled = "SELECT known, now() FROM settled"
	// updateSettled never goes back, although several instances do the same.
	updateSettled = "UPDATE settled SET known = greatest(known, $1)"
	// resetSettled is for a clock that has gone back.
	resetSettled = "UPDATE settled SET known = least(known, $1)"
)

// Settled implements lost.Store.
type Settled struct{ Database *store.Store }

// Settled implements lost.Store.
func (s Settled) Settled(ctx context.Context) (until, now time.Time, err error) {
	err = s.Database.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, selectSettled).Scan(&until, &now) })
	return until, now, err
}

// Settle implements lost.Store.
func (s Settled) Settle(ctx context.Context, until time.Time) error {
	return s.write(ctx, updateSettled, until)
}

// Reset implements lost.Store.
func (s Settled) Reset(ctx context.Context, until time.Time) error {
	return s.write(ctx, resetSettled, until)
}

// write changes the time.
func (s Settled) write(ctx context.Context, statement string, until time.Time) error {
	return s.Database.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement, until)
		return err
	})
}
