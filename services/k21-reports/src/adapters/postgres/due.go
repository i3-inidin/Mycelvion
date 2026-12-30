// Work that is due at some time. All instances of the unit do it; the database gives each piece to one of
// them.

package postgres

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
)

const (
	// duePause is the time between two looks for work.
	duePause = time.Second
	// faultPause is the time until work is tried again that ended with an error of K21 itself, so that
	// the work behind it does not wait for it.
	faultPause = time.Minute
)

// The statements about work that is due.
const (
	planWork = "INSERT INTO due (duty, about, at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING"
	nextWork = `SELECT about, attempts FROM due WHERE duty = $1 AND at <= now() ORDER BY at LIMIT 1
FOR UPDATE SKIP LOCKED`
	workLater   = "UPDATE due SET attempts = attempts + 1, at = now() + $3::interval WHERE duty = $1 AND about = $2"
	workDone    = "DELETE FROM due WHERE duty = $1 AND about = $2"
	workWaiting = "SELECT count(*) FROM due WHERE duty = $1 AND attempts > 0"
)

// Plan implements desk.Ledger.
func (l *ledger) Plan(ctx context.Context, duty desk.Duty, about wire.ID, at time.Time) error {
	_, err := l.tx.Exec(ctx, planWork, string(duty), string(about), at)
	return err
}

// Doer does work inside of a change; the domain says how.
type Doer interface {
	Do(ctx context.Context, ledger desk.Ledger, work desk.Work) (desk.Result, error)
}

// Work does what is due as long as the unit runs. Every duty has its own way, so that one whose component
// does not answer holds up no other. The health report says what waits for another attempt.
func (r *Records) Work(base *unit.Base, doer Doer, duties ...desk.Duty) {
	for _, duty := range duties {
		made := &worker{records: r, doer: doer, duty: duty, log: base.Log}
		name := "work that is due: " + string(duty)
		base.Health.AddNotice(name, made.notice)
		base.Go(name, made.run)
	}
}

// worker does the work of one duty.
type worker struct {
	records *Records
	doer    Doer
	duty    desk.Duty
	log     *slog.Logger

	mu sync.Mutex
	// waiting is the number of pieces that were tried and are not done; reason says why the last one of
	// this instance was not.
	waiting int
	reason  error
}

// run does one piece after the other.
func (w *worker) run(ctx context.Context) error {
	for {
		found, err := w.next(ctx)
		if err != nil && ctx.Err() == nil {
			w.log.Warn("work that is due failed", "kind", string(w.duty), "error", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(duePause):
		}
	}
}

// next does the piece that is due first and reports whether there was one.
func (w *worker) next(ctx context.Context) (bool, error) {
	ctx, cancel := callctx.With(ctx, callctx.NewCall(incidents.Purpose))
	defer cancel()
	var work *desk.Work
	var result desk.Result
	var waiting int
	err := w.records.store.Write(ctx, func(tx pgx.Tx) (err error) {
		if work, err = one(ctx, tx, w.workOf, nextWork, string(w.duty)); err != nil {
			return err
		}
		if work == nil {
			return tx.QueryRow(ctx, workWaiting, string(w.duty)).Scan(&waiting)
		}
		if result, err = w.doer.Do(ctx, &ledger{tx: tx, journal: w.records.journal}, *work); err != nil {
			return err
		}
		return w.settle(ctx, tx, *work, result)
	})
	switch {
	case err != nil && work == nil:
		return false, err
	case err != nil:
		return true, w.postpone(ctx, *work, err)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if work == nil {
		w.waiting = waiting
	} else {
		w.reason = result.Reason
	}
	return work != nil, nil
}

// workOf reads a piece of work from its row.
func (w *worker) workOf(row pgx.CollectableRow) (desk.Work, error) {
	found := desk.Work{Duty: w.duty}
	err := row.Scan(&found.About, &found.Attempts)
	return found, err
}

// settle ends a piece of work, or plans its next attempt.
func (w *worker) settle(ctx context.Context, tx pgx.Tx, work desk.Work, result desk.Result) error {
	if result.Again == 0 {
		_, err := tx.Exec(ctx, workDone, string(w.duty), string(work.About))
		return err
	}
	_, err := tx.Exec(ctx, workLater, string(w.duty), string(work.About), result.Again)
	return err
}

// postpone lets the work behind a piece go first that ended with an error, and returns that error.
func (w *worker) postpone(ctx context.Context, work desk.Work, fault error) error {
	err := w.records.store.Write(ctx, func(tx pgx.Tx) error {
		return w.settle(ctx, tx, work, desk.Result{Again: faultPause})
	})
	if err != nil {
		w.log.Warn("work that is due was not postponed", "kind", string(w.duty), "error", err)
	}
	return fmt.Errorf("%s: %w", work.About, fault)
}

// notice says for the health report how much waits, or nil.
func (w *worker) notice() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.waiting == 0:
		return nil
	case w.reason == nil:
		return fmt.Errorf("%d not done yet", w.waiting)
	default:
		return fmt.Errorf("%d not done yet: %w", w.waiting, w.reason)
	}
}
