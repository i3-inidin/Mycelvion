// What becomes due in data requests without anybody who calls: the next holders, repeats, holders whose
// data no legal hold keeps any more, the destruction of keys, and the alert about those that are missing.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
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

// late counts the requests that wait for too long a time, and knows which ones are due first.
type late struct {
	requests int
	// unrecorded has the number of those with a destroyed key that the evidence chain does not have, contradicted of
	// those with a certificate of a key that K18 does not know, and unproven of those that wait only for their proof
	// package.
	unrecorded, contradicted, unproven int
	// parts has their number by the component that they wait for, and by kind.
	parts map[string]map[requests.Kind]int
	// due has the day by which the first request of a kind has to be answered.
	due map[requests.Kind]time.Time
}

// newLate returns the count before the first request.
func newLate() late {
	return late{parts: map[string]map[requests.Kind]int{}, due: map[requests.Kind]time.Time{}}
}

// add counts a request if somebody is missing for too long, or if something is wrong with a certificate of K18, and
// notes when it is due.
func (l *late) add(request *requests.Request, now time.Time) {
	if first, known := l.due[request.Kind]; request.Owed() && (!known || request.Due.Before(first)) {
		l.due[request.Kind] = request.Due
	}
	if request.Unrecorded(now) {
		l.unrecorded++
	}
	if request.Contradicted() {
		l.contradicted++
	}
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
	var said []string
	if l.requests > 0 {
		said = append(said, fmt.Sprintf("delayed: %d, waiting for %s", l.requests,
			strings.Join(slices.Sorted(maps.Keys(l.parts)), ", ")))
	}
	if l.unrecorded > 0 {
		said = append(said, fmt.Sprintf("with keys that k18 has destroyed without an entry in k13 for an hour: %d",
			l.unrecorded))
	}
	if l.contradicted > 0 {
		said = append(said, fmt.Sprintf("with keys of which k18 has given a certificate and says now that there were "+
			"none: %d", l.contradicted))
	}
	if l.unproven > 0 {
		said = append(said, fmt.Sprintf("without a proof package for an hour: %d", l.unproven))
	}
	return strings.Join(said, "; ")
}

// Proceed looks at every request that has not ended, and ends those for which nothing is left to do. The
// notice names the delayed ones. An error in one request does not hold up the others, but without the
// evidence chain all of them wait, and so they do as long as the database was not compared with it. If K18
// does not answer, it gets no more orders in this round, and everything else is done.
func (r *Requests) Proceed(ctx context.Context) (notice string, err error) {
	open, err := r.unfinished(ctx)
	if err != nil {
		return "", err
	}
	found, orders := newLate(), true
	var finished []*requests.Request
	for _, id := range open {
		request, failure := r.proceed(ctx, id, orders)
		stopped, known := problem.As(failure)
		if known && stopped.HasReason("halted.evidence") || errors.Is(failure, losses.ErrNotCompared) {
			return "", failure
		}
		if known && stopped.HasReason("halted.keys") {
			orders = false
		}
		err = errors.Join(err, failure)
		if request != nil {
			found.add(request, r.Now())
		}
		if request != nil && request.Finished() {
			finished = append(finished, request)
		}
	}
	r.measure(found)
	unproven, failure := r.finish(ctx, finished)
	found.unproven = unproven
	return found.notice(), errors.Join(err, failure)
}

// measure reports for each component how many requests wait for it, also that there are none, and for each
// kind how much time is left for the request that is due first.
func (r *Requests) measure(found late) {
	for _, kind := range requests.Kinds {
		r.Measure(kind, requests.KeyService, found.parts[requests.KeyService][kind])
		for _, holder := range r.Holders {
			r.Measure(kind, holder.Component, found.parts[holder.Component][kind])
		}
	}
	now, left := r.Now(), map[requests.Kind]time.Duration{}
	for kind, due := range found.due {
		left[kind] = due.Sub(now)
	}
	r.Remaining(left)
}

// unfinished returns the requests that have not ended, the oldest first.
func (r *Requests) unfinished(ctx context.Context) (found []wire.ID, err error) {
	err = r.Database.Read(ctx, func(tx pgx.Tx) error {
		if err := r.Comparison.check(ctx, tx); err != nil {
			return err
		}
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
// Orders says whether K18 gets any. That it does not answer is an error too, but all the rest is kept.
func (r *Requests) proceed(
	ctx context.Context, id wire.ID, orders bool,
) (request *requests.Request, err error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(privacy.Purpose))
	defer cancel()
	var unanswered error
	err = r.Database.Write(ctx, func(tx pgx.Tx) error {
		if err := r.Comparison.check(ctx, tx); err != nil {
			return err
		}
		if request, err = r.lock(ctx, tx, lockFree, id); err != nil || request == nil {
			return err
		}
		now := r.Now()
		held, err := r.held(ctx, tx, request.Subject)
		if err != nil {
			return err
		}
		released := request.Release(held, now)
		asked, err := r.ask(ctx, tx, request)
		if err != nil {
			return err
		}
		destroyed := false
		if orders {
			destroyed, unanswered = r.destroy(ctx, request, held, now)
		}
		told, err := r.tell(ctx, tx, request)
		if err != nil || !released && !asked && !destroyed && !told {
			return err
		}
		return r.save(ctx, tx, *request)
	})
	return request, errors.Join(err, unanswered)
}

// tell writes down once that nothing of the person is left, and once that somebody is missing for too long.
// It says whether it has.
func (r *Requests) tell(ctx context.Context, tx pgx.Tx, request *requests.Request) (bool, error) {
	erased, err := r.erased(ctx, request)
	if err != nil {
		return false, err
	}
	delayed, err := r.delay(ctx, tx, request)
	return erased || delayed, err
}

// held returns the holders whose data of a person a legal hold keeps.
func (r *Requests) held(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) ([]string, error) {
	rows, err := tx.Query(ctx, heldFor, string(person))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// erased proves once that nothing of the person is left. It says whether it has.
func (r *Requests) erased(ctx context.Context, request *requests.Request) (done bool, err error) {
	if !request.Destroyed() || request.Erased != (wire.EvidenceRef{}) {
		return false, nil
	}
	if request.Erased, err = r.Journal.Erased(ctx, *request); err != nil {
		return false, err
	}
	request.Entries = append(request.Entries, request.Erased)
	return true, nil
}

// delay tells once that somebody is missing for too long. It says whether it has.
func (r *Requests) delay(ctx context.Context, tx pgx.Tx, request *requests.Request) (bool, error) {
	missing := request.Delay(r.Now())
	if len(missing) == 0 {
		return false, nil
	}
	entry, err := r.prove(ctx, request, requests.Step{Change: requests.WasDelayed, Missing: missing})
	if err != nil {
		return false, err
	}
	return true, r.Journal.Late(ctx, tx, *request, missing, entry)
}
