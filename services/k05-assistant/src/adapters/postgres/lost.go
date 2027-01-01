// Until when every question has its end in the evidence chain (K05 LLD 2.6).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	selectSettled = "SELECT known, now() FROM settled"
	// updateSettled never goes back, although several instances do the same.
	updateSettled = "UPDATE settled SET known = greatest(known, $1)"
	// resetSettled is for a clock that has gone back.
	resetSettled = "UPDATE settled SET known = least(known, $1)"
)

// Settled implements lost.Store.
func (s *Store) Settled(ctx context.Context) (until, now time.Time, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, selectSettled).Scan(&until, &now) })
	return until, now, err
}

// Settle implements lost.Store.
func (s *Store) Settle(ctx context.Context, until time.Time) error {
	_, err := s.change(ctx, updateSettled, until)
	return err
}

// Reset implements lost.Store.
func (s *Store) Reset(ctx context.Context, until time.Time) error {
	_, err := s.change(ctx, resetSettled, until)
	return err
}
