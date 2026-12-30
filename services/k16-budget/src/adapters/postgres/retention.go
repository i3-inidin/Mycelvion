// The end of retention: what is too old is deleted, unless a legal hold keeps it (K16 LLD 2 and 4.3).

package postgres

import (
	"context"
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

	forgetUsage = `DELETE FROM usage WHERE id IN
  (SELECT id FROM usage WHERE principal = $1 AND at < $2 LIMIT $3)`
	forgetReservations = `DELETE FROM reservation WHERE id IN
  (SELECT id FROM reservation WHERE principal = $1 AND state <> 'open' AND ended < $2 LIMIT $3)`
	forgetCounters = `DELETE FROM counter WHERE id IN
  (SELECT id FROM counter WHERE person = $1 AND ends < $2 LIMIT $3)`
)

// Holds knows whether a legal hold keeps what K16 has about a person.
type Holds interface {
	Keep(ctx context.Context, person wire.Pseudonym) (bool, error)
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
