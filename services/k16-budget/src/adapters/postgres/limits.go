// Limits for actions: all that an action names have room for it, or nothing is taken.

package postgres

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reservations"
)

const (
	selectLimit  = "SELECT id::text, area, name, unit, maximum, period, key FROM action_limit "
	limitsByName = selectLimit + "WHERE area = $1 AND name = ANY ($2)"
)

// Judgement proves the verdict about an action and turns it into the answer of the request. It runs
// in the transaction of the check, so without proof nothing is reserved.
type Judgement = func(ctx context.Context, verdict limits.Verdict) (*server.Answer, error)

// Check takes room for an action in every limit that it names. When one has too little, or the area
// does not have it, nothing is taken.
func (l *Ledger) Check(
	ctx context.Context, request *server.Request, wish reservations.Reservation, action limits.Action,
	judge Judgement,
) (*server.Answer, error) {
	return l.proven(ctx, request, func(tx pgx.Tx) (*server.Answer, error) {
		verdict, err := l.check(ctx, tx, &wish, action)
		if err == nil && verdict.Allows() {
			err = take(ctx, tx, wish)
		}
		if err != nil {
			return nil, err
		}
		return judge(ctx, verdict)
	})
}

// check says whether an action fits, and adds to the wish what it holds then.
func (l *Ledger) check(
	ctx context.Context, tx pgx.Tx, wish *reservations.Reservation, action limits.Action,
) (limits.Verdict, error) {
	var verdict limits.Verdict
	names := action.Names()
	defined, err := listLimits(ctx, tx, limitsByName, string(wish.Costs.Area), names)
	if err != nil {
		return verdict, err
	}
	shares, err := action.Shares(defined)
	if err != nil {
		return verdict, err
	}
	places := make([]place, len(shares))
	for index, share := range shares {
		period := l.Calendar.At(share.Limit.Period, wish.Created)
		places[index] = place{share.Limit.ID, period, share.Member, share.Person}
	}
	counters, err := lockPlaces(ctx, tx, places)
	if err != nil {
		return verdict, err
	}
	for index, at := range counters {
		name, quantity := shares[index].Limit.Name, shares[index].Quantity
		if !shares[index].Fits(int64(at.Used), int64(at.Reserved)) && !slices.Contains(verdict.Full, name) {
			verdict.Full = append(verdict.Full, name)
		}
		wish.Holds = append(wish.Holds, reservations.Hold{Counter: at.id, Limit: name, Reserved: quantity})
	}
	verdict.Undefined = slices.DeleteFunc(names, func(name string) bool {
		return slices.ContainsFunc(defined, func(each limits.Limit) bool { return each.Name == name })
	})
	return verdict, nil
}

// proven carries out a request whose entry in the evidence chain is written before it takes effect.
// Its transaction is open until K13 has answered, so only some of the connections serve such requests.
func (l *Ledger) proven(
	ctx context.Context, request *server.Request, work func(tx pgx.Tx) (*server.Answer, error),
) (*server.Answer, error) {
	select {
	case l.proving <- struct{}{}:
	case <-ctx.Done():
		return nil, l.catalogue.New("unavailable.deadline", problem.WithCause(ctx.Err()))
	}
	defer func() { <-l.proving }()
	return l.carryOut(ctx, request, work)
}

// listLimits returns the limits that a statement finds.
func listLimits(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]limits.Limit, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (limits.Limit, error) {
		var each limits.Limit
		err := row.Scan(&each.ID, &each.Area, &each.Name, &each.Unit, &each.Maximum, &each.Period, &each.Key)
		return each, err
	})
}
