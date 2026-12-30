// Administration of budgets and limits. The entry in the evidence chain belongs to every change: it is
// written in the transaction, before the change takes effect, and without it nothing changes.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
)

const (
	insertBudget = `INSERT INTO budget (id, area, scope, subject, amount, period, hard, thresholds)
VALUES ($1, $2, $3, $4, $5, $6, $7, coalesce($8::integer[], '{}'))`
	budgetOfArea = selectBudget + "WHERE id = $1 AND area = $2 FOR UPDATE"
	updateBudget = "UPDATE budget SET amount = $2, hard = $3, thresholds = coalesce($4::integer[], '{}') WHERE id = $1"
	deleteBudget = "DELETE FROM budget WHERE id = $1"

	insertLimit = `INSERT INTO action_limit (id, area, name, unit, maximum, period, key)
VALUES ($1, $2, $3, $4, $5, $6, coalesce($7::text[], '{}'))`
	limitOfArea = selectLimit + "WHERE id = $1 AND area = $2 FOR UPDATE"
	updateLimit = "UPDATE action_limit SET maximum = $2 WHERE id = $1"
	deleteLimit = "DELETE FROM action_limit WHERE id = $1"

	// lockRunning finds the counters of a budget in periods that are not over.
	lockRunning = selectHeld + "WHERE owner = $1 AND ends > $2 AND (used > 0 OR exhausted) ORDER BY id FOR UPDATE"

	deleteCounters = `DELETE FROM counter
USING (SELECT id FROM counter WHERE owner = $1 ORDER BY id FOR UPDATE) AS held WHERE counter.id = held.id`
)

// Proving writes a change into the evidence chain and returns the answer of the request.
type Proving[T any] = func(ctx context.Context, changed T) (*server.Answer, error)

// CreateBudget sets a budget, or returns budgets.ErrExists.
func (l *Ledger) CreateBudget(
	ctx context.Context, request *server.Request, wanted budgets.Budget, prove Proving[budgets.Budget],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		_, err := tx.Exec(ctx, insertBudget, string(wanted.ID), string(wanted.Area), string(wanted.Scope),
			wanted.Subject, int64(wanted.Amount), string(wanted.Period), wanted.Hard, wanted.Thresholds)
		if err != nil {
			return nil, clash(err, "budget_once", budgets.ErrExists)
		}
		return prove(ctx, wanted)
	})
}

// ChangeBudget changes a budget and tells others what it has reached now. What is used stays.
func (l *Ledger) ChangeBudget(
	ctx context.Context, request *server.Request, change budgets.Change, prove Proving[budgets.Budget],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		budget, err := findBudget(ctx, tx, change.Area, change.ID)
		if err != nil {
			return nil, err
		}
		budget = change.Apply(budget)
		_, err = tx.Exec(ctx, updateBudget, string(budget.ID), int64(budget.Amount), budget.Hard, budget.Thresholds)
		if err != nil {
			return nil, clash(err, "budget_once", budgets.ErrExists)
		}
		answer, err := prove(ctx, budget)
		if err != nil {
			return nil, err
		}
		// The counters are locked last, so no reservation waits for K13.
		return answer, l.adjust(ctx, tx, budget)
	})
}

// adjust brings the running counters of a budget in line with its change.
func (l *Ledger) adjust(ctx context.Context, tx pgx.Tx, budget budgets.Budget) error {
	counters, err := lockCounters(ctx, tx, lockRunning, string(budget.ID), l.Now())
	if err != nil {
		return err
	}
	for index := range counters {
		at := &counters[index]
		at.Count = budget.Adjust(at.Count)
		if err := l.tell(ctx, tx, at); err != nil {
			return err
		}
	}
	return save(ctx, tx, counters)
}

// DeleteBudget deletes a budget with its counters. Usage stays recorded.
func (l *Ledger) DeleteBudget(
	ctx context.Context, request *server.Request, area wire.Area, id wire.ID, prove Proving[budgets.Budget],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		budget, err := findBudget(ctx, tx, area, id)
		if err != nil {
			return nil, err
		}
		answer, err := prove(ctx, budget)
		if err != nil {
			return nil, err
		}
		return answer, remove(ctx, tx, deleteBudget, id)
	})
}

// CreateLimit defines a limit, or returns limits.ErrExists.
func (l *Ledger) CreateLimit(
	ctx context.Context, request *server.Request, wanted limits.Limit, prove Proving[limits.Limit],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		_, err := tx.Exec(ctx, insertLimit, string(wanted.ID), string(wanted.Area), wanted.Name, string(wanted.Unit),
			wanted.Maximum, string(wanted.Period), wanted.Key)
		if err != nil {
			return nil, clash(err, "action_limit_once", limits.ErrExists)
		}
		return prove(ctx, wanted)
	})
}

// ChangeLimit gives a limit another maximum. What is used stays.
func (l *Ledger) ChangeLimit(
	ctx context.Context, request *server.Request, change limits.Change, prove Proving[limits.Limit],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		limit, err := findLimit(ctx, tx, change.Area, change.ID)
		if err != nil {
			return nil, err
		}
		limit.Maximum = change.Maximum
		if _, err := tx.Exec(ctx, updateLimit, string(limit.ID), limit.Maximum); err != nil {
			return nil, err
		}
		return prove(ctx, limit)
	})
}

// DeleteLimit deletes a limit with its counters. Actions that need it are denied from then on.
func (l *Ledger) DeleteLimit(
	ctx context.Context, request *server.Request, area wire.Area, id wire.ID, prove Proving[limits.Limit],
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		limit, err := findLimit(ctx, tx, area, id)
		if err != nil {
			return nil, err
		}
		answer, err := prove(ctx, limit)
		if err != nil {
			return nil, err
		}
		return answer, remove(ctx, tx, deleteLimit, id)
	})
}

// findBudget locks a budget of an area, so that changes of it come one after the other.
func findBudget(ctx context.Context, tx pgx.Tx, area wire.Area, id wire.ID) (budgets.Budget, error) {
	found, err := list(ctx, tx, budgetOfArea, string(id), string(area))
	if err != nil {
		return budgets.Budget{}, err
	}
	if len(found) == 0 {
		return budgets.Budget{}, budgets.ErrUnknown
	}
	return found[0], nil
}

// findLimit locks a limit of an area.
func findLimit(ctx context.Context, tx pgx.Tx, area wire.Area, id wire.ID) (limits.Limit, error) {
	found, err := listLimits(ctx, tx, limitOfArea, string(id), string(area))
	if err != nil {
		return limits.Limit{}, err
	}
	if len(found) == 0 {
		return limits.Limit{}, limits.ErrUnknown
	}
	return found[0], nil
}

// remove deletes a budget or limit with its counters. A reservation that holds something there still
// ends as it should; what it held is gone.
func remove(ctx context.Context, tx pgx.Tx, statement string, id wire.ID) error {
	batch := &pgx.Batch{}
	batch.Queue(statement, string(id))
	batch.Queue(deleteCounters, string(id))
	return tx.SendBatch(ctx, batch).Close()
}

// clash returns the error for a budget or limit that is there already.
func clash(err error, constraint string, exists error) error {
	if store.Repeats(err, constraint) {
		return exists
	}
	return err
}
