// Budgets with what counts in them now, and the limits of an area.

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
)

const (
	budgetsOfArea = selectBudget + "WHERE area = $1"
	limitsOfArea  = selectLimit + "WHERE area = $1 ORDER BY name"

	countsAt = `SELECT wanted.place, counter.used, counter.reserved, counter.exhausted, counter.people
FROM unnest($1::text[]::uuid[], $2::timestamptz[], $3::text[]) WITH ORDINALITY
  AS wanted (owner, starts, member, place)
JOIN counter USING (owner, starts, member)`

	// ownParts adds up what one principal has used and reserved since a moment, in an area or, there, as
	// a member of a group.
	ownParts = `SELECT wanted.place,
  (SELECT coalesce(sum(cost), 0)::bigint FROM usage WHERE principal = $1 AND area = $2
    AND at >= wanted.starts AND (wanted.team = '' OR wanted.team = ANY (groups))),
  (SELECT coalesce(sum(amount), 0)::bigint FROM reservation WHERE principal = $1 AND area = $2
    AND state = 'open' AND created >= wanted.starts AND (wanted.team = '' OR wanted.team = ANY (groups)))
FROM unnest($3::timestamptz[], $4::text[]) WITH ORDINALITY AS wanted (starts, team, place)`
)

// BudgetsIn returns the budgets of an area. Those of people come without a count, because everybody has
// a counter of their own there.
func (l *Ledger) BudgetsIn(ctx context.Context, area wire.Area) ([]budgets.State, error) {
	return l.inPeriod(ctx, budgetsOfArea, string(area))
}

// inPeriod returns the budgets that a statement finds, with what counts in each as a whole in the
// running period.
func (l *Ledger) inPeriod(ctx context.Context, statement string, arguments ...any) ([]budgets.State, error) {
	var found []budgets.State
	err := l.database.Read(ctx, func(tx pgx.Tx) error {
		all, err := list(ctx, tx, statement, arguments...)
		if err != nil {
			return err
		}
		places, now := make([]place, len(all)), l.Now()
		for index, each := range all {
			places[index] = placeOf(each, l.Calendar.At(each.Period, now), "")
		}
		found, err = states(ctx, tx, all, places)
		return err
	})
	return found, err
}

// BudgetsOf returns the budgets in which the costs of somebody count, each with what that person alone
// has used and reserved. Whether a budget is exhausted depends on everybody.
func (l *Ledger) BudgetsOf(ctx context.Context, somebody budgets.Attribution) ([]budgets.State, error) {
	applying, places, err := l.applying(ctx, &somebody, l.Now())
	if err != nil {
		return nil, err
	}
	var found []budgets.State
	err = l.database.Read(ctx, func(tx pgx.Tx) error {
		if found, err = states(ctx, tx, applying, places); err != nil {
			return err
		}
		return own(ctx, tx, somebody, found, places)
	})
	return found, err
}

// LimitsIn returns the limits of an area by their names.
func (l *Ledger) LimitsIn(ctx context.Context, area wire.Area) ([]limits.Limit, error) {
	var found []limits.Limit
	err := l.database.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = listLimits(ctx, tx, limitsOfArea, string(area))
		return err
	})
	return found, err
}

// states returns budgets with what their counters at the places have. Where nothing was counted yet,
// there is no counter.
func states(ctx context.Context, tx pgx.Tx, all []budgets.Budget, places []place) ([]budgets.State, error) {
	size := len(all)
	found := make([]budgets.State, size)
	owners, members, starts := make([]string, size), make([]string, size), make([]time.Time, size)
	for index, at := range places {
		found[index].Budget = all[index]
		owners[index], members[index], starts[index] = string(at.owner), at.member, at.period.Start
	}
	rows, err := tx.Query(ctx, countsAt, owners, starts, members)
	if err != nil {
		return nil, err
	}
	var index int
	var count budgets.Count
	row := []any{&index, &count.Used, &count.Reserved, &count.Exhausted, &count.People}
	_, err = pgx.ForEachRow(rows, row, func() error {
		found[index-1].Count = count
		return nil
	})
	return found, err
}

// own replaces the sums of everybody by those of one principal. In a budget of people the counter has
// only that one's costs already.
func own(
	ctx context.Context, tx pgx.Tx, somebody budgets.Attribution, found []budgets.State, places []place,
) error {
	teams, starts := make([]string, len(found)), make([]time.Time, len(found))
	for index, each := range found {
		if each.Scope == budgets.Group {
			teams[index] = each.Subject
		}
		starts[index] = places[index].period.Start
	}
	rows, err := tx.Query(ctx, ownParts, string(somebody.Principal), string(somebody.Area), starts, teams)
	if err != nil {
		return err
	}
	var index int
	var part budgets.Count
	_, err = pgx.ForEachRow(rows, []any{&index, &part.Used, &part.Reserved}, func() error {
		if state := &found[index-1]; state.Scope != budgets.User {
			state.Count.Used, state.Count.Reserved = part.Used, part.Reserved
		}
		return nil
	})
	return err
}
