// The end of reservations: commit, release and expiry.

package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

const (
	// pause is the time between two rounds of what no request does.
	pause = time.Second
	// expiryBatch bounds the reservations that expire in one transaction.
	expiryBatch = 100

	knowPeriod  = "INSERT INTO period (length, starts) VALUES ($1, $2) ON CONFLICT (length) DO NOTHING"
	beginPeriod = "UPDATE period SET starts = $2 WHERE length = $1 AND starts < $2"
)

// Find returns a reservation, or reservations.ErrUnknown.
func (l *Ledger) Find(ctx context.Context, id wire.ID) (reservations.Reservation, error) {
	var found reservations.Reservation
	err := l.database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = find(ctx, tx, reservationByID, id)
		return err
	})
	return found, err
}

// Commit ends a reservation of a component with what was really used, and records the cost of a call.
func (l *Ledger) Commit(
	ctx context.Context, component string, id wire.ID, actual reservations.Actual,
) (reservations.Reservation, error) {
	return l.settle(ctx, component, id, func(found *reservations.Reservation) ([]reservations.Change, error) {
		return found.Commit(actual)
	})
}

// Release ends a reservation of a component whose call or action does not take place.
func (l *Ledger) Release(ctx context.Context, component string, id wire.ID) (reservations.Reservation, error) {
	return l.settle(ctx, component, id, func(found *reservations.Reservation) ([]reservations.Change, error) {
		return found.Release(l.Now())
	})
}

// settle ends a reservation under a lock on its row.
func (l *Ledger) settle(
	ctx context.Context, component string, id wire.ID,
	end func(found *reservations.Reservation) ([]reservations.Change, error),
) (reservations.Reservation, error) {
	var settled reservations.Reservation
	err := l.database.Write(ctx, func(tx pgx.Tx) error {
		found, err := find(ctx, tx, lockReservation, id)
		if err != nil {
			return err
		}
		if found.Component != component {
			return reservations.ErrUnknown
		}
		before := found.State
		changes, err := end(&found)
		settled = found
		if err != nil || found.State == before {
			return err
		}
		if err := l.apply(ctx, tx, found.Costs.Principal, changes); err != nil {
			return err
		}
		if found.State == reservations.Committed && found.IsOfAmount() {
			if err := record(ctx, tx, found); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, settleReservation, string(id), string(found.State), found.Settled, found.Model,
			int64(found.Amount), l.Now())
		return err
	})
	return settled, err
}

// find returns the reservation that a statement finds by its identifier.
func find(ctx context.Context, tx pgx.Tx, statement string, id wire.ID) (reservations.Reservation, error) {
	rows, err := tx.Query(ctx, statement, string(id))
	if err != nil {
		return reservations.Reservation{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, readReservation)
	if errors.Is(err, pgx.ErrNoRows) {
		return found, reservations.ErrUnknown
	}
	return found, err
}

// Run does what no request does, as long as the unit runs. A failure is tried again with the next
// round; whether the database is there is part of the unit's health.
func (l *Ledger) Run(log *slog.Logger) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		failing := false
		for ctx.Err() == nil {
			err := l.Round(ctx)
			if err != nil && !failing && ctx.Err() == nil {
				log.Warn("expired reservations and new periods wait", "error", err)
			}
			failing = err != nil
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
		}
		return nil
	}
}

// Round gives back what expired reservations hold, tells others which periods have begun, and measures
// the budgets of the areas.
func (l *Ledger) Round(ctx context.Context) error {
	for {
		expired, err := l.expire(ctx)
		if err != nil {
			return err
		}
		if expired < expiryBatch {
			break
		}
	}
	for _, length := range []periods.Length{periods.Day, periods.Week, periods.Month} {
		if err := l.begin(ctx, length); err != nil {
			return err
		}
	}
	return l.measure(ctx)
}

// expire ends reservations whose lease is over and returns how many. Those that a request or another
// instance is working on are left to them.
func (l *Ledger) expire(ctx context.Context) (int, error) {
	expired := 0
	err := l.database.Write(ctx, func(tx pgx.Tx) error {
		now := l.Now()
		rows, err := tx.Query(ctx, lockExpired, now, expiryBatch)
		if err != nil {
			return err
		}
		over, err := pgx.CollectRows(rows, readReservation)
		if err != nil || len(over) == 0 {
			return err
		}
		var changes []reservations.Change
		ids := make([]string, len(over))
		for index := range over {
			freed, err := over[index].Release(now)
			if err != nil {
				return err
			}
			changes, ids[index] = append(changes, freed...), string(over[index].ID)
		}
		if err := l.apply(ctx, tx, "", changes); err != nil {
			return err
		}
		expired = len(over)
		_, err = tx.Exec(ctx, expireReservations, ids, now)
		return err
	})
	return expired, err
}

// begin tells others that a period has begun. Only the first of several instances does, and none when
// the installation starts for the first time.
func (l *Ledger) begin(ctx context.Context, length periods.Length) error {
	starts := l.Calendar.At(length, l.Now()).Start
	if l.begun[length].Equal(starts) {
		return nil
	}
	err := l.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, knowPeriod, string(length), starts); err != nil {
			return err
		}
		begun, err := tx.Exec(ctx, beginPeriod, string(length), starts)
		if err != nil || begun.RowsAffected() == 0 {
			return err
		}
		return l.Journal.Began(ctx, tx, length, starts)
	})
	if err == nil {
		l.begun[length] = starts
	}
	return err
}
