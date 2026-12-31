// What people read about the runs. Everything is read in one area, so nobody learns of another.

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

const (
	pageOfRuns = "SELECT " + runColumns + ` FROM quality_run
WHERE area = $1 AND ($2 = '' OR test_set = $2) AND ($3 = '' OR id < $3) ORDER BY id DESC LIMIT $4`
	oneRun       = "SELECT " + runColumns + " FROM quality_run WHERE area = $1 AND id = $2"
	completedRun = "SELECT " + runColumns + ` FROM quality_run
WHERE area = $1 AND test_set = $2 AND state = 'completed' ORDER BY id DESC LIMIT 1`
	firstRun = "SELECT started FROM quality_run WHERE area = $1 AND test_set = $2 ORDER BY id LIMIT 1"
)

// Runs returns a page of runs, the newest first.
func (r *Records) Runs(ctx context.Context, wanted running.Page) (found []running.Run, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, pageOfRuns, string(wanted.Area), wanted.TestSet, string(wanted.Before), wanted.Limit)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (running.Run, error) { return runOf(row) })
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Run returns a run with its verdicts, or running.ErrUnknown.
func (r *Records) Run(
	ctx context.Context, area wire.Area, id wire.ID,
) (run running.Run, verdicts []judging.Verdict, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		if run, err = known(tx.QueryRow(ctx, oneRun, string(area), string(id))); err != nil {
			return err
		}
		verdicts, err = verdictsOf(ctx, tx, string(id))
		return err
	})
	if err != nil {
		return running.Run{}, nil, err
	}
	return run, verdicts, nil
}

// Completed returns the last completed run of a test set, or running.ErrUnknown.
func (r *Records) Completed(ctx context.Context, area wire.Area, testSet string) (run running.Run, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		run, err = known(tx.QueryRow(ctx, completedRun, string(area), testSet))
		return err
	})
	if err != nil {
		return running.Run{}, err
	}
	return run, nil
}

// First returns when the first run of a test set began, or running.ErrUnknown.
func (r *Records) First(ctx context.Context, area wire.Area, testSet string) (began time.Time, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, firstRun, string(area), testSet).Scan(&began)
		if errors.Is(err, pgx.ErrNoRows) {
			return running.ErrUnknown
		}
		return err
	})
	return began, err
}

// known reads a run that somebody asks for.
func known(row pgx.Row) (running.Run, error) {
	run, err := runOf(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return running.Run{}, running.ErrUnknown
	}
	return run, err
}
