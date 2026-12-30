// What K17 wants for a person: their records, or their erasure (K16 LLD 4.3).

package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/records"
)

const (
	hasRecords = "SELECT EXISTS (SELECT FROM usage WHERE principal = $1)"
	recordsOf  = `SELECT id::text, at, area, groups, agent, task, model, cost, input_tokens, output_tokens,
  coalesce(run::text, '') FROM usage WHERE principal = $1 AND id > $2 ORDER BY id LIMIT $3`

	eraseBudgets = "DELETE FROM budget WHERE scope = 'user' AND subject = $1 RETURNING " + budgetFields

	eraseReservations = "DELETE FROM reservation WHERE principal = $1 AND state IN ('committed', 'released')"
	// The others can still be committed: a call that runs has to say what it cost.
	unnameReservations = `UPDATE reservation SET principal = '', agent = '', groups = '{}', run = NULL
WHERE principal = $1`

	// lockCountersOf locks what the next two change, in the order of all others.
	lockCountersOf = "SELECT id FROM counter WHERE person = $1 OR $1 = ANY (people) ORDER BY id FOR UPDATE"
	eraseCounters  = "DELETE FROM counter WHERE person = $1"
	// That somebody was there still counts for who may see an amount.
	unnameCounters = "UPDATE counter SET people = array_replace(people, $1, '') WHERE $1 = ANY (people)"

	// eraseUsage takes the starts of the days for which usage is kept, the oldest first.
	eraseUsage = `WITH gone AS (
  DELETE FROM usage WHERE principal = $1
  RETURNING at, area, task, model, cost, calls, input_tokens, output_tokens
), kept AS (
  INSERT INTO usage (id, at, area, principal, personal, groups, agent, task, model, cost, calls, input_tokens,
    output_tokens)
  SELECT gen_random_uuid(), ($2::timestamptz[])[width_bucket(at, $2::timestamptz[])] AS day, area, '', true,
    '{}'::text[], '', task, model, sum(cost), sum(calls), sum(input_tokens), sum(output_tokens)
  FROM gone WHERE at >= ($2::timestamptz[])[1] GROUP BY day, area, task, model
)
SELECT count(*) FROM gone`
)

// HasRecords reports whether there are usage records of a person.
func (l *Ledger) HasRecords(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (found bool, err error) {
	err = tx.QueryRow(ctx, hasRecords, string(person)).Scan(&found)
	return found, err
}

// Records returns usage records of a person, the oldest first: at most records.Page that follow another
// one, or the first ones. More says that others follow them.
func (l *Ledger) Records(
	ctx context.Context, person wire.Pseudonym, after wire.ID,
) (found []records.Record, more bool, err error) {
	if after == "" {
		after = "00000000-0000-0000-0000-000000000000"
	}
	err = l.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, recordsOf, string(person), string(after), records.Page+1)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (records.Record, error) {
			var each records.Record
			each.Costs.Principal = person
			err := row.Scan(&each.ID, &each.At, &each.Costs.Area, &each.Costs.Groups, &each.Costs.Agent, &each.Task,
				&each.Model, &each.Cost, &each.Usage.Input, &each.Usage.Output, &each.Run)
			return each, err
		})
		return err
	})
	if len(found) > records.Page {
		return found[:records.Page], true, err
	}
	return found, false, err
}

// Erase deletes what is kept about a person, and reports whether there was anything. What others still
// need stays without the person: the sum of their usage for each day, area, task type and model, and
// reservations whose cost is not known yet.
func (l *Ledger) Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error) {
	if !person.IsPerson() {
		return false, fmt.Errorf("%q is no person whose data can be erased", person)
	}
	found, err := l.eraseBudgets(ctx, tx, person)
	if err != nil {
		return false, err
	}
	// Reservations are locked before counters, as when they end.
	for _, statement := range []string{
		eraseReservations, unnameReservations, lockCountersOf, eraseCounters, unnameCounters,
	} {
		done, err := tx.Exec(ctx, statement, string(person))
		if err != nil {
			return false, err
		}
		found += done.RowsAffected()
	}
	var usage int64
	if err := tx.QueryRow(ctx, eraseUsage, string(person), l.daysKept()).Scan(&usage); err != nil {
		return false, err
	}
	remembered, err := once.Erase(ctx, tx, person)
	return found+usage > 0 || remembered, err
}

// eraseBudgets deletes the budgets that are for a person alone. Nothing will count in them any more.
func (l *Ledger) eraseBudgets(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (int64, error) {
	own, err := list(ctx, tx, eraseBudgets, string(person))
	if err != nil {
		return 0, err
	}
	for _, budget := range own {
		if err := l.Journal.Deleted(ctx, tx, budget); err != nil {
			return 0, err
		}
	}
	return int64(len(own)), nil
}

// daysKept returns the starts of the days for which usage is kept.
func (l *Ledger) daysKept() []time.Time {
	now := l.Now()
	days := l.Calendar.Divide(periods.Period{Start: records.LimitsAt(l.Calendar, now).Usage, End: now}, periods.Day)
	starts := make([]time.Time, len(days))
	for index, day := range days {
		starts[index] = day.Start
	}
	return starts
}
