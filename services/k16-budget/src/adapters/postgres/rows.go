// Rows of budgets, reservations and usage.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

const (
	budgetFields = "id::text, area, scope, subject, amount, period, hard, thresholds"
	selectBudget = "SELECT " + budgetFields + " FROM budget "
	budgetsByID  = selectBudget + "WHERE id = ANY ($1::text[]::uuid[])"
	// budgetsFor finds the budgets of an area that can matter to a principal and its agent. Those of
	// groups are all there, because only K02 knows the groups of the principal.
	budgetsFor = selectBudget + `WHERE area = $1 AND
  (scope IN ('area', 'group') OR subject = ANY ($2) OR scope = 'user' AND starts_with(subject, 'group:'))`

	insertReservation = `INSERT INTO reservation (id, component, area, principal, agent, groups, task, model, run,
  amount, state, created, expires, counters, limits, reserved)
VALUES ($1, $2, $3, $4, $5, coalesce($6::text[], '{}'), $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`
	reserveCounters = `UPDATE counter SET reserved = counter.reserved + held.reserved
FROM unnest($1::bigint[], $2::bigint[]) AS held (id, reserved) WHERE counter.id = held.id`

	selectReservation = `SELECT id::text, component, area, principal, agent, groups, task, model,
  coalesce(run::text, ''), amount, state, settled, created, expires, counters, limits, reserved FROM reservation `
	reservationByID = selectReservation + "WHERE id = $1"
	lockReservation = reservationByID + " FOR UPDATE"
	lockExpired     = selectReservation + `WHERE state = 'open' AND expires <= $1
ORDER BY expires LIMIT $2 FOR UPDATE SKIP LOCKED`
	settleReservation = `UPDATE reservation SET state = $2, settled = $3, model = $4, amount = $5, ended = $6
WHERE id = $1`
	expireReservations = "UPDATE reservation SET state = 'expired', ended = $2 WHERE id = ANY ($1::text[]::uuid[])"

	insertUsage = `INSERT INTO usage (id, at, area, principal, personal, groups, agent, task, model, cost, calls,
  input_tokens, output_tokens, run)
VALUES ($1, $2, $3, $4, $5, coalesce($6::text[], '{}'), $7, $8, $9, $10, 1, $11, $12, nullif($13, '')::uuid)`
)

// list returns the budgets that a statement finds.
func list(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]budgets.Budget, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (budgets.Budget, error) {
		var each budgets.Budget
		err := row.Scan(&each.ID, &each.Area, &each.Scope, &each.Subject, &each.Amount, &each.Period, &each.Hard,
			&each.Thresholds)
		return each, err
	})
}

// take writes a new reservation, and into its counters what it holds there.
func take(ctx context.Context, tx pgx.Tx, made reservations.Reservation) error {
	size := len(made.Holds)
	counters, limits, reserved := make([]int64, size), make([]string, size), make([]int64, size)
	for index, hold := range made.Holds {
		counters[index], limits[index], reserved[index] = hold.Counter, hold.Limit, hold.Reserved
	}
	batch := &pgx.Batch{}
	batch.Queue(reserveCounters, counters, reserved)
	batch.Queue(insertReservation, string(made.ID), made.Component, string(made.Costs.Area),
		string(made.Costs.Principal), string(made.Costs.Agent), made.Costs.Groups, made.Task, made.Model,
		string(made.Run), int64(made.Amount), string(made.State), made.Created, made.Expires,
		counters, limits, reserved)
	return tx.SendBatch(ctx, batch).Close()
}

// readReservation reads a row of selectReservation.
func readReservation(row pgx.CollectableRow) (reservations.Reservation, error) {
	var found reservations.Reservation
	var counters, reserved []int64
	var limits []string
	err := row.Scan(&found.ID, &found.Component, &found.Costs.Area, &found.Costs.Principal, &found.Costs.Agent,
		&found.Costs.Groups, &found.Task, &found.Model, &found.Run, &found.Amount, &found.State, &found.Settled,
		&found.Created, &found.Expires, &counters, &limits, &reserved)
	if err != nil {
		return found, err
	}
	for index := range counters {
		found.Holds = append(found.Holds, reservations.Hold{
			Counter: counters[index], Limit: limits[index], Reserved: reserved[index],
		})
	}
	return found, nil
}

// record writes the usage of a committed call, with the time of its reservation.
func record(ctx context.Context, tx pgx.Tx, settled reservations.Reservation) error {
	costs := settled.Costs
	_, err := tx.Exec(ctx, insertUsage, string(wire.NewID()), settled.Created, string(costs.Area),
		string(costs.Principal), people.IsBehind(costs.Principal), costs.Groups, string(costs.Agent),
		settled.Task, settled.Model, int64(settled.Amount), settled.Usage.Input, settled.Usage.Output,
		string(settled.Run))
	return err
}
