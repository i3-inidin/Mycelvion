// Counters: finding, locking and changing them.

package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/money"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

// The statements about counters. A transaction first creates those that are missing, always in the
// same order, and then locks what it changes in the order of the identifiers. So two transactions
// never wait for each other.
const (
	createCounters = `INSERT INTO counter (owner, starts, ends, member, person)
SELECT * FROM unnest($1::text[]::uuid[], $2::timestamptz[], $3::timestamptz[], $4::text[], $5::text[])
  AS wanted (owner, starts, ends, member, person)
ORDER BY owner, starts, member
ON CONFLICT ON CONSTRAINT counter_once DO NOTHING`

	lockWanted = `SELECT wanted.place, counter.id, counter.used, counter.reserved, counter.exhausted
FROM unnest($1::text[]::uuid[], $2::timestamptz[], $3::text[]) WITH ORDINALITY
  AS wanted (owner, starts, member, place)
JOIN counter USING (owner, starts, member)
ORDER BY counter.id FOR UPDATE OF counter`

	markExhausted = `INSERT INTO counter (owner, starts, ends, member, person, exhausted)
VALUES ($1, $2, $3, $4, $5, true)
ON CONFLICT ON CONSTRAINT counter_once DO UPDATE SET exhausted = true WHERE NOT counter.exhausted`

	selectHeld = "SELECT id, owner::text, starts, used, reserved, announced, exhausted, people FROM counter "
	lockHeld   = selectHeld + "WHERE id = ANY ($1) ORDER BY id FOR UPDATE"

	changeCounter = `UPDATE counter SET used = $2, reserved = $3, exhausted = $4,
  announced = coalesce($5::integer[], '{}'), people = coalesce($6::text[], '{}') WHERE id = $1`
)

// place says which counter is meant: that of a budget or limit in a period, and there of a member. A
// counter that is about a person names that person.
type place struct {
	owner          wire.ID
	period         periods.Period
	member, person string
}

// placeOf returns the place of a counter of a budget. Only budgets of people have members.
func placeOf(budget budgets.Budget, period periods.Period, member string) place {
	at := place{owner: budget.ID, period: period, member: member}
	if wire.Pseudonym(member).IsPerson() {
		at.person = member
	}
	return at
}

// counter is a counter whose row the transaction has locked.
type counter struct {
	budgets.Count

	id int64
}

// lockPlaces locks the counters at the places, in their order, and creates those that are missing.
func lockPlaces(ctx context.Context, tx pgx.Tx, places []place) ([]counter, error) {
	if len(places) == 0 {
		return nil, nil
	}
	size := len(places)
	owners, members, persons := make([]string, size), make([]string, size), make([]string, size)
	starts, ends := make([]time.Time, size), make([]time.Time, size)
	for index, at := range places {
		owners[index], members[index], persons[index] = string(at.owner), at.member, at.person
		starts[index], ends[index] = at.period.Start, at.period.End
	}
	locked, found := make([]counter, size), 0
	batch := &pgx.Batch{}
	batch.Queue(createCounters, owners, starts, ends, members, persons)
	batch.Queue(lockWanted, owners, starts, members).Query(func(rows pgx.Rows) error {
		var index int
		var each counter
		row := []any{&index, &each.id, &each.Used, &each.Reserved, &each.Exhausted}
		_, err := pgx.ForEachRow(rows, row, func() error {
			locked[index-1] = each
			found++
			return nil
		})
		return err
	})
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return nil, err
	}
	if found != size {
		return nil, fmt.Errorf("%d of %d counters are there", found, size)
	}
	return locked, nil
}

// held is a locked counter with the budget it belongs to, or nil for one of a limit.
type held struct {
	counter

	budget *budgets.Budget
	starts time.Time
}

// lockCounters locks the counters that a statement finds. Those of a deleted budget or limit are gone.
func lockCounters(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]held, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	var owners []string
	counters, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (held, error) {
		var at held
		var owner string
		err := row.Scan(&at.id, &owner, &at.starts, &at.Used, &at.Reserved, &at.Announced, &at.Exhausted, &at.People)
		owners = append(owners, owner)
		return at, err
	})
	if err != nil {
		return nil, err
	}
	known, err := list(ctx, tx, budgetsByID, owners)
	if err != nil {
		return nil, err
	}
	for index, owner := range owners {
		found := slices.IndexFunc(known, func(each budgets.Budget) bool { return string(each.ID) == owner })
		if found >= 0 {
			counters[index].budget = &known[found]
		}
	}
	return counters, nil
}

// apply brings into the counters what the end of a reservation of somebody changes, and tells others
// what they may know about it.
func (l *Ledger) apply(ctx context.Context, tx pgx.Tx, by wire.Pseudonym, changes []reservations.Change) error {
	due := make(map[int64]reservations.Change, len(changes))
	ids := make([]int64, 0, len(changes))
	for _, each := range changes {
		sum, known := due[each.Counter]
		if !known {
			ids = append(ids, each.Counter)
		}
		sum.Used, sum.Reserved = sum.Used+each.Used, sum.Reserved+each.Reserved
		due[each.Counter] = sum
	}
	if len(ids) == 0 {
		return nil
	}
	counters, err := lockCounters(ctx, tx, lockHeld, ids)
	if err != nil {
		return err
	}
	for index := range counters {
		at := &counters[index]
		at.Used += money.Amount(due[at.id].Used)
		at.Reserved += money.Amount(due[at.id].Reserved)
		if due[at.id].Used == 0 || at.budget == nil {
			continue
		}
		if at.budget.NeedsPeople() {
			at.People = l.Least.With(at.People, by)
		}
		if err := l.tell(ctx, tx, at); err != nil {
			return err
		}
	}
	return save(ctx, tx, counters)
}

// save writes locked counters back.
func save(ctx context.Context, tx pgx.Tx, counters []held) error {
	if len(counters) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, at := range counters {
		batch.Queue(changeCounter, at.id, int64(at.Used), int64(at.Reserved), at.Exhausted, at.Announced, at.People)
	}
	return tx.SendBatch(ctx, batch).Close()
}

// tell announces what a budget has reached, each only once in a period.
func (l *Ledger) tell(ctx context.Context, tx pgx.Tx, at *held) error {
	if at.budget.Shows(at.Count, l.Least) {
		for _, percent := range at.budget.Reached(at.Count) {
			if err := l.Journal.Reached(ctx, tx, *at.budget, at.starts, percent); err != nil {
				return err
			}
			at.Announced = append(at.Announced, percent)
		}
	}
	if at.Exhausted || !at.budget.IsExhausted(at.Count) {
		return nil
	}
	at.Exhausted = true
	return l.Journal.Exhausted(ctx, tx, *at.budget, at.starts)
}
