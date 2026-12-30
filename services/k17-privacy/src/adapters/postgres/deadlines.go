// What becomes due in data requests without anybody who calls: the next holders, repeats, holders whose
// data no legal hold keeps any more, and the alert about those that are missing.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

const (
	unfinished = "SELECT id::text FROM data_request WHERE ended IS NULL ORDER BY id"
	// lockFree leaves out a request that has ended in the meantime, or that somebody else is changing at the
	// moment. The next round sees it.
	lockFree = "SELECT id FROM data_request WHERE id = $1 AND ended IS NULL FOR UPDATE SKIP LOCKED"
	// heldFor returns the holders whose data of a person a legal hold keeps.
	heldFor = `SELECT DISTINCT unnest(holders) FROM legal_hold JOIN legal_hold_person ON hold = id
WHERE person = $1 AND ` + inForce
)

// late counts the requests that holders have not confirmed after too long a time.
type late struct {
	requests int
	// parts has their number by holder and kind.
	parts map[string]map[requests.Kind]int
}

// add counts a request if holders are missing for too long.
func (l *late) add(request *requests.Request) {
	missing := request.Missing()
	if request.Delayed.IsZero() || len(missing) == 0 {
		return
	}
	l.requests++
	for _, each := range missing {
		if l.parts[each] == nil {
			l.parts[each] = map[requests.Kind]int{}
		}
		l.parts[each][request.Kind]++
	}
}

// notice says how many there are and who is missing; it is empty if there are none.
func (l *late) notice() string {
	if l.requests == 0 {
		return ""
	}
	return fmt.Sprintf("delayed: %d, waiting for %s", l.requests,
		strings.Join(slices.Sorted(maps.Keys(l.parts)), ", "))
}

// Proceed looks at every request that has not ended. The notice names the delayed ones. An error in one
// request does not hold up the others; when a provider does not answer, all of them wait.
func (r *Requests) Proceed(ctx context.Context) (notice string, err error) {
	open, err := r.unfinished(ctx)
	if err != nil {
		return "", err
	}
	found := late{parts: map[string]map[requests.Kind]int{}}
	for _, id := range open {
		request, failure := r.proceed(ctx, id)
		if stopped, known := problem.As(failure); known && stopped.Class == problem.Halted {
			return "", failure
		}
		err = errors.Join(err, failure)
		if failure == nil && request != nil {
			found.add(request)
		}
	}
	for _, holder := range r.Holders {
		for _, kind := range requests.Kinds {
			r.Measure(kind, holder.Component, found.parts[holder.Component][kind])
		}
	}
	return found.notice(), err
}

// unfinished returns the requests that have not ended, the oldest first.
func (r *Requests) unfinished(ctx context.Context) (found []wire.ID, err error) {
	err = r.Database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, unfinished)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return found, err
}

// proceed does what is due in one request and returns it; nil if it has ended or somebody else has it.
func (r *Requests) proceed(ctx context.Context, id wire.ID) (request *requests.Request, err error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(privacy.Purpose))
	defer cancel()
	err = r.Database.Write(ctx, func(tx pgx.Tx) error {
		if request, err = r.lock(ctx, tx, lockFree, id); err != nil || request == nil {
			return err
		}
		rows, err := tx.Query(ctx, heldFor, string(request.Subject))
		if err != nil {
			return err
		}
		held, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		released := request.Release(held, r.Now())
		delayed, err := r.delay(ctx, tx, request)
		if err != nil {
			return err
		}
		asked, err := r.ask(ctx, tx, request)
		if err != nil || !released && !delayed && !asked {
			return err
		}
		return r.save(ctx, tx, *request)
	})
	return request, err
}

// delay tells once that holders are missing for too long. It says whether it has.
func (r *Requests) delay(ctx context.Context, tx pgx.Tx, request *requests.Request) (bool, error) {
	missing := request.Delay(r.Now())
	if len(missing) == 0 {
		return false, nil
	}
	entry, err := r.Journal.Changed(ctx, *request, requests.Step{Change: requests.WasDelayed, Missing: missing})
	if err != nil {
		return false, err
	}
	return true, r.Journal.Late(ctx, tx, *request, missing, entry)
}
