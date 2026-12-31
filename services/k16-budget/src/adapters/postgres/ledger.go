// Package postgres keeps budgets, what counts in them, and reservations in the unit's own database
// (K16 LLD 2). A counter changes only under a lock on its row, so calls at the same time cannot
// overspend a budget together.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/budgets"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Groups knows to which groups a person belongs.
type Groups interface {
	Of(ctx context.Context, person wire.Pseudonym) ([]string, error)
}

// Journal tells others what has happened. What it writes belongs to the transaction of the change.
type Journal interface {
	// Reached says that a percentage of a budget is used in the period that starts then.
	Reached(ctx context.Context, tx pgx.Tx, budget budgets.Budget, starts time.Time, percent int) error
	// Exhausted says that a hard budget has refused something or is used up.
	Exhausted(ctx context.Context, tx pgx.Tx, budget budgets.Budget, starts time.Time) error
	// Deleted says that a budget is gone, because the person it was for was erased.
	Deleted(ctx context.Context, tx pgx.Tx, budget budgets.Budget) error
	// Began says that a period has begun.
	Began(ctx context.Context, tx pgx.Tx, length periods.Length, starts time.Time) error
}

// Rules are the settings of the installation, and what the ledger needs from others.
type Rules struct {
	Calendar periods.Calendar
	Least    people.Least
	Groups   Groups
	Journal  Journal
	Holds    Holds
	// Proving is how many transactions may wait for K13 at a time.
	Proving int
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time
}

// Ledger keeps budgets and reservations.
type Ledger struct {
	Rules

	database  *store.Store
	catalogue *problem.Catalogue
	// begun has the periods that the database knows to have begun.
	begun map[periods.Length]time.Time
	// proving has a place for every transaction that may wait for K13.
	proving chan struct{}
	levels  levels

	mu sync.Mutex
	// overdue says why something that is too old is still there.
	overdue error
}

// NewLedger returns the ledger in a database that has the schema of Migrations.
func NewLedger(database *store.Store, catalogue *problem.Catalogue, rules Rules) *Ledger {
	return &Ledger{
		Rules: rules, database: database, catalogue: catalogue, begun: map[periods.Length]time.Time{},
		proving: make(chan struct{}, rules.Proving), levels: newLevels(database.Telemetry()),
	}
}

// Reply turns a reservation into the answer of the request. It runs in the transaction of the change,
// so that a repeat of the request gets the same answer.
type Reply = func(made reservations.Reservation) *server.Answer

// Reserve takes room for a call in every budget in which its cost counts. When a hard one has too
// little, nothing is taken, and the error is budgets.ErrNoRoom.
func (l *Ledger) Reserve(
	ctx context.Context, request *server.Request, wish reservations.Reservation, reply Reply,
) (*server.Answer, error) {
	applying, places, err := l.applying(ctx, &wish.Costs, wish.Created)
	if err != nil {
		return nil, err
	}
	var unmarked []int
	answer, err := l.carryOut(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		counters, err := lockPlaces(ctx, tx, places)
		if err != nil {
			return nil, err
		}
		var refusals []error
		for index, at := range counters {
			wish.Holds = append(wish.Holds, reservations.Hold{Counter: at.id, Reserved: int64(wish.Amount)})
			if applying[index].Fits(at.Count, wish.Amount) {
				continue
			}
			refusals = append(refusals, fmt.Errorf("%w: %s", budgets.ErrNoRoom, applying[index].ID))
			if !at.Exhausted {
				unmarked = append(unmarked, index)
			}
		}
		if len(refusals) > 0 {
			return nil, errors.Join(refusals...)
		}
		if err := take(ctx, tx, wish); err != nil {
			return nil, err
		}
		return reply(wish), nil
	})
	for _, index := range unmarked {
		if err := l.exhaust(ctx, applying[index], places[index]); err != nil {
			return nil, err
		}
	}
	return answer, err
}

// carryOut runs the work of a request in one transaction. A repeat of the request gets the answer of
// the first one.
func (l *Ledger) carryOut(
	ctx context.Context, request *server.Request, work func(tx pgx.Tx) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := l.database.Write(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, l.catalogue, request, func() (*server.Answer, error) { return work(tx) })
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// applying returns the budgets in which costs count that arise now, each with the place of its counter.
// The costs get those groups of their person that have a budget; K02 is asked for them only when there
// is such a budget.
func (l *Ledger) applying(
	ctx context.Context, costs *budgets.Attribution, now time.Time,
) ([]budgets.Budget, []place, error) {
	var candidates []budgets.Budget
	err := l.database.Read(ctx, func(tx pgx.Tx) (err error) {
		candidates, err = list(ctx, tx, budgetsFor,
			string(costs.Area), []string{string(costs.Principal), string(costs.Agent)})
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if named := budgets.GroupsOf(candidates); len(named) > 0 && costs.Principal.IsPerson() {
		groups, err := l.Groups.Of(ctx, costs.Principal)
		if err != nil {
			return nil, nil, err
		}
		costs.Groups = slices.DeleteFunc(named, func(group string) bool { return !slices.Contains(groups, group) })
	}
	var applying []budgets.Budget
	var places []place
	for _, each := range candidates {
		if member, applies := each.Counts(*costs); applies {
			applying = append(applying, each)
			places = append(places, placeOf(each, l.Calendar.At(each.Period, now), member))
		}
	}
	return applying, places, nil
}

// exhaust notes that a budget has refused something, in a transaction of its own, because the one of
// the request is undone. Others hear of it once in a period.
func (l *Ledger) exhaust(ctx context.Context, budget budgets.Budget, at place) error {
	return l.database.Write(ctx, func(tx pgx.Tx) error {
		marked, err := tx.Exec(ctx, markExhausted,
			string(at.owner), at.period.Start, at.period.End, at.member, at.person)
		if err != nil || marked.RowsAffected() == 0 {
			return err
		}
		return l.Journal.Exhausted(ctx, tx, budget, at.period.Start)
	})
}
