// Test runs in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/refusal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// The statements about test runs. What can never change is not among what an update writes.
const (
	runColumns = `id, entry, coalesce(draft, ''), revalidation, incident, subject, reason, state, manifest_hash,
  suite_hash, started, started_by, ended, problem, report_hash, evidence,
  (SELECT count(*) FROM test WHERE test.run = test_run.id AND test.state = 'ended'),
  (SELECT count(*) FROM test WHERE test.run = test_run.id)`
	wholeRun = "SELECT " + runColumns + ", plan, report FROM test_run "
	runByID  = wholeRun + "WHERE id = $1"
	// lockRun keeps out every other change of the run.
	lockRun = runByID + " FOR UPDATE"
	// finishedRun takes a run that nobody else is looking at.
	finishedRun = wholeRun + `WHERE state = 'running'
  AND NOT EXISTS (SELECT 1 FROM test WHERE test.run = test_run.id AND test.state <> 'ended')
ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`

	runsOfDraft = "SELECT " + runColumns + ` FROM test_run
WHERE draft = $1 AND ($2::text = '' OR id < $2::text COLLATE "C") ORDER BY id DESC LIMIT $3`

	failedBefore = `SELECT count(*) FROM test_run
WHERE entry = $1 AND manifest_hash = $2 AND suite_hash = $3 AND reason <> 'author' AND state = 'failed'`

	addRun = `INSERT INTO test_run
  (id, entry, draft, revalidation, incident, subject, reason, state, manifest_hash, suite_hash, plan, started,
   started_by)
VALUES ($1, $2, nullif($3::text, ''), $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`

	saveRun = `UPDATE test_run SET state = $2, ended = $3, problem = $4, report = $5, report_hash = $6, evidence = $7
WHERE id = $1`

	planOfEntry = "SELECT plan FROM test_run WHERE id = $1 AND entry = $2"
	draftInTest = "SELECT EXISTS (SELECT 1 FROM test_run WHERE draft = $1 AND state IN ('running', 'review'))"
)

// runOf reads a run without its content from a row that can have more columns.
func runOf(row pgx.CollectableRow, more ...any) (runs.Run, error) {
	var found runs.Run
	var started time.Time
	var ended *time.Time
	var evidence []byte
	err := row.Scan(append([]any{
		&found.ID, &found.Entry, &found.Draft, &found.Revalidation, &found.Incident, &found.Subject, &found.Reason,
		&found.State, &found.ManifestHash, &found.SuiteHash, &started, &found.StartedBy, &ended, &found.Problem,
		&found.ReportHash, &evidence, &found.Progress.Done, &found.Progress.Of,
	}, more...)...)
	if err != nil {
		return runs.Run{}, err
	}
	found.Started = wire.At(started)
	if ended != nil {
		found.Ended = wire.At(*ended)
	}
	return found, decode(evidence, &found.Evidence)
}

// wholeRunOf reads a run with its plan and its report.
func wholeRunOf(row pgx.CollectableRow) (runs.Run, error) {
	var plan, report []byte
	found, err := runOf(row, &plan, &report)
	if err != nil {
		return runs.Run{}, err
	}
	if err := decode(plan, &found.Plan); err != nil {
		return runs.Run{}, err
	}
	return found, decode(report, &found.Report)
}

// decode reads a column with JSON into a value. An empty column changes nothing.
func decode(text []byte, into any) error {
	if text == nil {
		return nil
	}
	if err := json.Unmarshal(text, into); err != nil {
		return fmt.Errorf("content of a test run: %w", err)
	}
	return nil
}

// written returns a value as JSON for a column, or NULL for one that is not there.
func written[T any](value *T) (*string, error) {
	if value == nil {
		return nil, nil
	}
	text, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("content for the database: %w", err)
	}
	made := string(text)
	return &made, nil
}

// Run implements runs.Records.
func (b *Builder) Run(ctx context.Context, id wire.ID) (*runs.Run, error) {
	var found *runs.Run
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, wholeRunOf, runByID, string(id))
		return err
	})
	return found, err
}

// Runs implements runs.Records.
func (b *Builder) Runs(ctx context.Context, draft, before wire.ID, limit int) ([]runs.Run, error) {
	var found []runs.Run
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, func(row pgx.CollectableRow) (runs.Run, error) { return runOf(row) },
			runsOfDraft, string(draft), string(before), limit)
		return err
	})
	return found, err
}

// Tested implements drafts.Records.
func (b *Builder) Tested(ctx context.Context, entry, run wire.ID) (*drafts.Tested, error) {
	var found *drafts.Tested
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, func(row pgx.CollectableRow) (drafts.Tested, error) {
			var text []byte
			var plan runs.Plan
			if err := row.Scan(&text); err != nil {
				return drafts.Tested{}, err
			}
			err := decode(text, &plan)
			return drafts.Tested{Template: plan.Template, Suite: plan.Suite}, err
		}, planOfEntry, string(run), string(entry))
		return err
	})
	return found, err
}

// FailedBefore implements runs.Book.
func (b *book) FailedBefore(ctx context.Context, run runs.Run) (failed int, err error) {
	err = b.tx.QueryRow(ctx, failedBefore, string(run.Entry), string(run.ManifestHash), string(run.SuiteHash)).
		Scan(&failed)
	return failed, err
}

// AddRun implements runs.Book.
func (b *book) AddRun(ctx context.Context, run runs.Run, tests []runs.Test) error {
	plan, err := written(&run.Plan)
	if err != nil {
		return err
	}
	_, err = b.tx.Exec(ctx, addRun, string(run.ID), string(run.Entry), string(run.Draft), string(run.Revalidation),
		string(run.Incident), run.Subject, string(run.Reason), string(run.State), string(run.ManifestHash),
		string(run.SuiteHash), plan, run.Started.Time, string(run.StartedBy))
	if store.Repeats(err, "test_run_active") {
		return refusal.New(refusal.RunActive, "a test run of exactly this state has not ended")
	}
	if err != nil {
		return err
	}
	_, err = b.tx.CopyFrom(ctx, pgx.Identifier{"test"}, []string{"id", "run", "case_id", "number", "state", "due"},
		pgx.CopyFromSlice(len(tests), func(index int) ([]any, error) {
			each := tests[index]
			return []any{string(each.ID), string(each.Run), each.Case, each.Number, string(each.State), each.Due}, nil
		}))
	return err
}

// Run implements runs.Book.
func (b *book) Run(ctx context.Context, id wire.ID) (*runs.Run, error) {
	return one(ctx, b.tx, wholeRunOf, lockRun, string(id))
}

// Finished implements runs.Book.
func (b *book) Finished(ctx context.Context) (*runs.Run, error) {
	return one(ctx, b.tx, wholeRunOf, finishedRun)
}

// SaveRun implements runs.Book.
func (b *book) SaveRun(ctx context.Context, run runs.Run) error {
	report, err := written(run.Report)
	if err != nil {
		return err
	}
	evidence, err := written(run.Evidence)
	if err != nil {
		return err
	}
	var ended *time.Time
	if !run.Ended.IsZero() {
		ended = &run.Ended.Time
	}
	_, err = b.tx.Exec(ctx, saveRun, string(run.ID), string(run.State), ended, run.Problem, report,
		string(run.ReportHash), evidence)
	return err
}

// InTest implements drafts.Book.
func (b *book) InTest(ctx context.Context, draft wire.ID) (tested bool, err error) {
	err = b.tx.QueryRow(ctx, draftInTest, string(draft)).Scan(&tested)
	return tested, err
}

// Prove implements runs.Book.
func (b *book) Prove(ctx context.Context, run runs.Run) (wire.EvidenceRef, error) {
	return b.builder.journal.Prove(ctx, run)
}

// Conclude implements runs.Book.
func (b *book) Conclude(ctx context.Context, run runs.Run) error {
	if err := b.SaveRun(ctx, run); err != nil {
		return err
	}
	return b.builder.journal.Announce(ctx, b.tx, run)
}

// AnnounceVersion implements runs.Book.
func (b *book) AnnounceVersion(ctx context.Context, version runs.Published) error {
	return b.builder.journal.AnnounceVersion(ctx, b.tx, version)
}
