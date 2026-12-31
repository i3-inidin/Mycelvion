// Package postgres keeps the quality runs in the unit's own database (K15 LLD 4.2 and 4.4). The database
// also sees to it that only one run takes place at a time, however many instances of the unit there are.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

const (
	// silence is how long a run goes on without a sign of life before it counts as interrupted. A question
	// and the wait for a checkpoint take no longer than a few minutes.
	silence = 10 * time.Minute
	// kept is how many months a run is kept, as long as the measurements of the platform (K15 LLD 2).
	kept = 13
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) { return fs.Sub(migrations, "migrations") }

// Open connects the unit with its database and brings the schema to this version.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "")
}

// Teller tells the other components what has got worse.
type Teller interface {
	// Worse does so in the transaction that keeps the run: either both happen or nothing.
	Worse(ctx context.Context, tx pgx.Tx, run running.Run, found judging.Regression) error
}

// Records implements running.Records.
type Records struct {
	store  *store.Store
	teller Teller
	// interrupted is the code of a run that nobody carries out any more.
	interrupted string
	// instance is the name of this process in the runs that it carries out.
	instance wire.ID
}

// New returns the records in a database. When the unit ends, so does the run that it carries out.
func New(database *store.Store, teller Teller, catalogue *problem.Catalogue) *Records {
	made := &Records{
		store: database, teller: teller,
		interrupted: catalogue.New("unavailable.interrupted").First().Code, instance: wire.NewID(),
	}
	database.Last(made.leave)
	return made
}

// The statements about runs.
const (
	runColumns = `id, test_set, test_set_version, area, platform_version, reason, state, questions,
  started, ended, error, results`
	lastRun = "SELECT " + runColumns + " FROM quality_run WHERE test_set = $1 ORDER BY id DESC LIMIT 1"

	beginRun = `INSERT INTO quality_run
  (id, test_set, test_set_version, area, platform_version, reason, state, questions, started, instance)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	seenRun = "UPDATE quality_run SET seen = now() WHERE id = $1 AND state = 'running'"
	endRun  = `UPDATE quality_run SET state = $2, ended = $3, error = $4, results = $5
WHERE id = $1 AND state = 'running'`

	interruptRuns = "UPDATE quality_run SET state = 'failed', ended = now(), error = $1 WHERE state = 'running' AND "
	leaveRuns     = interruptRuns + "instance = $2"
	silentRuns    = interruptRuns + "seen < now() - make_interval(secs => $2)"
	oldRuns       = "DELETE FROM quality_run WHERE started < now() - make_interval(months => $1)"
)

// leave ends the run that this process has carried out until now.
func (r *Records) leave(ctx context.Context) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, leaveRuns, r.interrupted, string(r.instance))
		return err
	})
}

// Tidy implements running.Records.
func (r *Records) Tidy(ctx context.Context) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, silentRuns, r.interrupted, silence.Seconds()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, oldRuns, kept)
		return err
	})
}

// Last implements running.Records.
func (r *Records) Last(ctx context.Context, testSet string) (found *running.Run, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		run, err := runOf(tx.QueryRow(ctx, lastRun, testSet))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = &run
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// Begin implements running.Records.
func (r *Records) Begin(ctx context.Context, run running.Run) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, beginRun, string(run.ID), run.TestSet, run.Version, string(run.Area), run.Platform,
			string(run.Reason), string(run.State), run.Questions, run.Started, string(r.instance))
		if store.Repeats(err, "quality_run_running") {
			return running.ErrRunning
		}
		return err
	})
}

// Alive implements running.Records.
func (r *Records) Alive(ctx context.Context, run wire.ID) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error { return change(ctx, tx, seenRun, string(run)) })
}

// Fail implements running.Records.
func (r *Records) Fail(ctx context.Context, run running.Run) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error { return end(ctx, tx, run) })
}

// end keeps the state and the results of a run that has ended.
func end(ctx context.Context, tx pgx.Tx, run running.Run) error {
	results, err := json.Marshal(run.Results)
	if err != nil {
		return fmt.Errorf("results of quality run %s: %w", run.ID, err)
	}
	return change(ctx, tx, endRun, string(run.ID), string(run.State), run.Ended, run.Error, results)
}

// change changes a run that is taking place.
func change(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) error {
	done, err := tx.Exec(ctx, statement, arguments...)
	if err == nil && done.RowsAffected() == 0 {
		return running.ErrEnded
	}
	return err
}

// runOf reads a run.
func runOf(row pgx.Row) (running.Run, error) {
	var run running.Run
	var ended *time.Time
	var results []byte
	err := row.Scan(&run.ID, &run.TestSet, &run.Version, &run.Area, &run.Platform, &run.Reason, &run.State,
		&run.Questions, &run.Started, &ended, &run.Error, &results)
	if err != nil {
		return running.Run{}, err
	}
	if ended != nil {
		run.Ended = *ended
	}
	if err := json.Unmarshal(results, &run.Results); err != nil {
		return running.Run{}, fmt.Errorf("results of quality run %s: %w", run.ID, err)
	}
	return run, nil
}
