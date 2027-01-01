// The tests of runs in the database, as a queue, and the calls of tools in them.

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// The statements about tests.
const (
	testColumns = "test.id, test.run, test.case_id, test.number, test.state, test.session, test.due, test.finding"

	testsOfRun    = "SELECT " + testColumns + " FROM test WHERE run = $1 ORDER BY case_id, number"
	testsOfCase   = "SELECT " + testColumns + ", transcript FROM test WHERE run = $1 AND case_id = $2 ORDER BY number"
	testOfSession = "SELECT " + testColumns + " FROM test WHERE session = $1"

	saveTest = `UPDATE test SET state = $2, session = $3, due = $4, finding = $5, transcript = $6 WHERE id = $1`
	// settleTest changes nothing if somebody else has taken the test in the meantime.
	settleTest = saveTest + " AND due = $7 AND state <> 'ended'"

	// lockQueue lets one instance after the other choose a test, so that never too many run.
	lockQueue = "SELECT pg_advisory_xact_lock(hashtextextended('tests', 0))"
	steps     = "SELECT " + testColumns + `, test_run.state <> 'running'
FROM test JOIN test_run ON test_run.id = test.run `
	nextRunning = steps + `WHERE test.state = 'running' AND test.due <= $1
ORDER BY test.due, test.id LIMIT 1 FOR UPDATE OF test SKIP LOCKED`
	// nextWaiting prefers the run with the fewest tests at K06, so that a long run does not keep up a short one.
	nextWaiting = steps + `WHERE test.state = 'waiting' AND test.due <= $1 AND test_run.state = 'running'
ORDER BY (SELECT count(*) FROM test other WHERE other.run = test.run AND other.state = 'running'), test.due, test.id
LIMIT 1 FOR UPDATE OF test SKIP LOCKED`
	takeTest = "UPDATE test SET state = 'running', due = $2 WHERE id = $1 RETURNING due"
	hasRoom  = "SELECT count(*) < $1 FROM test WHERE state = 'running'"

	transcriptOf  = "SELECT transcript FROM test WHERE id = $1"
	answeredCalls = "SELECT id FROM call WHERE test = $1 AND answered"
	// keepCall adds nothing to a test that has ended at K06, also when the judge still looks at it.
	keepCall = `INSERT INTO call (id, test, tool, operation, arguments, answered)
SELECT $1::text, test.id, $3::text, $4::text, $5::text, $6::boolean FROM test JOIN test_run ON test_run.id = test.run
WHERE test.id = $2 AND test.state = 'running' AND test.finding IS NULL AND test_run.state = 'running'`
)

// testOf reads a test from a row that can have more columns.
func testOf(row pgx.CollectableRow, more ...any) (runs.Test, error) {
	var found runs.Test
	var finding []byte
	err := row.Scan(append([]any{
		&found.ID, &found.Run, &found.Case, &found.Number, &found.State, &found.Session, &found.Due, &finding,
	}, more...)...)
	if err != nil || finding == nil {
		return found, err
	}
	found.Finding = &grading.Finding{}
	return found, decode(finding, found.Finding)
}

// plainTestOf reads a test without its transcript.
func plainTestOf(row pgx.CollectableRow) (runs.Test, error) { return testOf(row) }

// stepOf reads a test after which somebody has to look.
func stepOf(row pgx.CollectableRow) (runs.Step, error) {
	var found runs.Step
	var err error
	found.Test, err = testOf(row, &found.Over)
	return found, err
}

// TestsOf implements runs.Records.
func (b *Builder) TestsOf(ctx context.Context, run wire.ID, about string) ([]runs.Test, error) {
	var found []runs.Test
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, func(row pgx.CollectableRow) (runs.Test, error) {
			var transcript []byte
			test, err := testOf(row, &transcript)
			test.Transcript = transcript
			return test, err
		}, testsOfCase, string(run), about)
		return err
	})
	return found, err
}

// Transcript implements runs.Records.
func (b *Builder) Transcript(ctx context.Context, test wire.ID) (jsontext.Value, error) {
	var found []byte
	err := b.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, transcriptOf, string(test)).Scan(&found)
	})
	return found, err
}

// Answered implements runs.Records.
func (b *Builder) Answered(ctx context.Context, test wire.ID) ([]wire.ID, error) {
	var found []wire.ID
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, pgx.RowTo[wire.ID], answeredCalls, string(test))
		return err
	})
	return found, err
}

// Tests implements runs.Book.
func (b *book) Tests(ctx context.Context, run wire.ID) ([]runs.Test, error) {
	return all(ctx, b.tx, plainTestOf, testsOfRun, string(run))
}

// Room implements runs.Book.
func (b *book) Room(ctx context.Context) (room bool, err error) {
	err = b.tx.QueryRow(ctx, hasRoom, b.builder.testsAtOnce).Scan(&room)
	return room, err
}

// SaveTest implements runs.Book.
func (b *book) SaveTest(ctx context.Context, test runs.Test) error {
	values, err := valuesOf(test)
	if err != nil {
		return err
	}
	_, err = b.tx.Exec(ctx, saveTest, values...)
	return err
}

// valuesOf returns what a change of a test writes.
func valuesOf(test runs.Test) ([]any, error) {
	finding, err := written(test.Finding)
	if err != nil {
		return nil, err
	}
	var transcript *string
	if test.Transcript != nil {
		text := string(test.Transcript)
		transcript = &text
	}
	return []any{string(test.ID), string(test.State), string(test.Session), test.Due, finding, transcript}, nil
}

// Next implements runs.Queue.
func (b *Builder) Next(
	ctx context.Context, begin bool, until func(step runs.Step) time.Time,
) (*runs.Step, error) {
	var found *runs.Step
	err := b.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockQueue); err != nil {
			return err
		}
		step, err := b.choose(ctx, tx, begin)
		if err != nil || step == nil {
			return err
		}
		found = step
		return tx.QueryRow(ctx, takeTest, string(step.ID), until(*step)).Scan(&step.Due)
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// choose returns the test that is due. One that is at K06 comes before one that waits for its beginning.
func (b *Builder) choose(ctx context.Context, tx pgx.Tx, begin bool) (*runs.Step, error) {
	now := time.Now()
	step, err := one(ctx, tx, stepOf, nextRunning, now)
	if err != nil || step != nil || !begin {
		return step, err
	}
	var room bool
	if err := tx.QueryRow(ctx, hasRoom, b.testsAtOnce).Scan(&room); err != nil || !room {
		return nil, err
	}
	return one(ctx, tx, stepOf, nextWaiting, now)
}

// Settle implements runs.Queue.
func (b *Builder) Settle(ctx context.Context, step runs.Step, test runs.Test) error {
	values, err := valuesOf(test)
	if err != nil {
		return err
	}
	return b.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, settleTest, append(values, step.Due)...)
		return err
	})
}

// Session implements runs.Calls.
func (b *Builder) Session(ctx context.Context, session wire.ID) (*runs.Test, error) {
	var found *runs.Test
	err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = one(ctx, tx, plainTestOf, testOfSession, string(session))
		return err
	})
	return found, err
}

// Keep implements runs.Calls.
func (b *Builder) Keep(ctx context.Context, call runs.Call) (kept bool, err error) {
	err = b.store.Write(ctx, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, keepCall, string(call.ID), string(call.Test), call.Tool, call.Operation,
			string(call.Arguments), call.Answered)
		kept = done.RowsAffected() > 0
		return err
	})
	return kept, err
}
