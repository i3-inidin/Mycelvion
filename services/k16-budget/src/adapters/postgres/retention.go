// The end of retention: what is too old is deleted, unless a legal hold keeps it (K16 LLD 2 and 4.3).

package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/records"
)

// forgetBatch bounds the rows that one transaction deletes.
const forgetBatch = 5000

const (
	// withOld finds everybody of whom something is too old. People come last: only they need K17.
	withOld = `SELECT principal FROM (
  SELECT principal FROM usage WHERE at < $1
  UNION SELECT principal FROM reservation WHERE state <> 'open' AND ended < $2
  UNION SELECT person FROM counter WHERE ends < $3
) AS old ORDER BY starts_with(principal, 'p-'), principal`

	// Rows on which somebody works are left to them: another instance that deletes them too, or an
	// erasure.
	forgetUsage = `DELETE FROM usage WHERE id = ANY (ARRAY(
  SELECT id FROM usage WHERE principal = $1 AND at < $2 LIMIT $3 FOR UPDATE SKIP LOCKED))`
	forgetReservations = `DELETE FROM reservation WHERE id = ANY (ARRAY(
  SELECT id FROM reservation WHERE principal = $1 AND state <> 'open' AND ended < $2
  LIMIT $3 FOR UPDATE SKIP LOCKED))`
	forgetCounters = `DELETE FROM counter WHERE id = ANY (ARRAY(
  SELECT id FROM counter WHERE person = $1 AND ends < $2 LIMIT $3 FOR UPDATE SKIP LOCKED))`
)

// Holds knows whether a legal hold keeps what K16 has about a person.
type Holds interface {
	Keep(ctx context.Context, person wire.Pseudonym) (bool, error)
}

// Tidy deletes what is too old, as long as the unit runs. It looks again and again whether the limits
// have moved since the last success.
func (l *Ledger) Tidy(log *slog.Logger, pause time.Duration) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		var done time.Time
		failing := false
		for ctx.Err() == nil {
			if reached := records.LimitsAt(l.Calendar, l.Now()).Reservations; !reached.Equal(done) {
				err := l.Forget(ctx)
				if err == nil {
					done = reached
				} else if !failing && ctx.Err() == nil {
					log.Warn("records that are too old wait", "error", err)
				}
				failing = err != nil
				l.waits(err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(pause):
			}
		}
		return nil
	}
}

// waits keeps for the health report why the last look has failed; nil if it has not.
func (l *Ledger) waits(reason error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.overdue = reason
}

// Overdue says why there are records that are too old; nil if there are none.
func (l *Ledger) Overdue() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.overdue == nil {
		return nil
	}
	return fmt.Errorf("records that are too old wait: %w", l.overdue)
}

// Forget deletes what is too old. Of a person nothing goes when a legal hold keeps it. Nor does it when
// nobody can say whether one does: then the error of K17 comes back.
func (l *Ledger) Forget(ctx context.Context) error {
	old := records.LimitsAt(l.Calendar, l.Now())
	var all []wire.Pseudonym
	err := l.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, withOld, old.Usage, old.Reservations, old.Counters)
		if err != nil {
			return err
		}
		all, err = pgx.CollectRows(rows, pgx.RowTo[wire.Pseudonym])
		return err
	})
	if err != nil {
		return err
	}
	for _, principal := range all {
		if principal.IsPerson() {
			kept, err := l.Holds.Keep(ctx, principal)
			if err != nil {
				return err
			}
			if kept {
				continue
			}
		}
		if err := l.forget(ctx, principal, old); err != nil {
			return err
		}
	}
	return nil
}

// forget deletes what is too old of one principal.
func (l *Ledger) forget(ctx context.Context, principal wire.Pseudonym, old records.Limits) error {
	for _, each := range []struct {
		statement string
		limit     time.Time
	}{{forgetUsage, old.Usage}, {forgetReservations, old.Reservations}, {forgetCounters, old.Counters}} {
		for deleted := int64(forgetBatch); deleted == forgetBatch; {
			err := l.database.Write(ctx, func(tx pgx.Tx) error {
				done, err := tx.Exec(ctx, each.statement, string(principal), each.limit, forgetBatch)
				deleted = done.RowsAffected()
				return err
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}
