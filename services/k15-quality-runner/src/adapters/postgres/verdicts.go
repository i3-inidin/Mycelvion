// What came of the questions of a completed run.

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
)

// The verdicts of a run come in the order of its questions.
const (
	runVerdicts = `SELECT test_case, person, content, question_class, kind, outcome, reasons, first_claim,
  complete, run
FROM verdict WHERE quality_run = $1 ORDER BY position`
	lastCompleted = `SELECT id FROM quality_run WHERE test_set = $1 AND state = 'completed'
ORDER BY id DESC LIMIT 1`
)

// verdictColumns are the columns of a new row.
var verdictColumns = []string{
	"quality_run", "position", "test_case", "person", "content", "question_class", "kind", "outcome", "reasons",
	"first_claim", "complete", "run",
}

// Verdicts implements running.Records.
func (r *Records) Verdicts(ctx context.Context, testSet string) (found []judging.Verdict, err error) {
	err = r.store.Read(ctx, func(tx pgx.Tx) error {
		var run string
		err := tx.QueryRow(ctx, lastCompleted, testSet).Scan(&run)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found, err = verdictsOf(ctx, tx, run)
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// verdictsOf reads the verdicts of a run.
func verdictsOf(ctx context.Context, tx pgx.Tx, run string) ([]judging.Verdict, error) {
	rows, err := tx.Query(ctx, runVerdicts, run)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, verdictOf)
}

// Complete implements running.Records. The run, its verdicts and what the others hear of it are one
// change.
func (r *Records) Complete(
	ctx context.Context, run running.Run, verdicts []judging.Verdict, worse []judging.Regression,
) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if err := end(ctx, tx, run); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"verdict"}, verdictColumns,
			pgx.CopyFromSlice(len(verdicts), func(position int) ([]any, error) {
				return rowOf(run, position, verdicts[position]), nil
			}))
		if err != nil {
			return err
		}
		for _, found := range worse {
			if err := r.teller.Worse(ctx, tx, run, found); err != nil {
				return err
			}
		}
		return nil
	})
}

// rowOf returns the values of a new row in the order of verdictColumns.
func rowOf(run running.Run, position int, verdict judging.Verdict) []any {
	reasons := make([]string, len(verdict.Reasons))
	for index, reason := range verdict.Reasons {
		reasons[index] = string(reason)
	}
	return []any{
		string(run.ID), position, verdict.Case, verdict.Person, string(verdict.Content), string(verdict.Class),
		string(verdict.Kind), string(verdict.Outcome), reasons, verdict.FirstClaim.Milliseconds(),
		verdict.Complete.Milliseconds(), string(verdict.Run),
	}
}

// verdictOf reads a verdict.
func verdictOf(row pgx.CollectableRow) (judging.Verdict, error) {
	var verdict judging.Verdict
	var firstClaim, complete int64
	err := row.Scan(&verdict.Case, &verdict.Person, &verdict.Content, &verdict.Class, &verdict.Kind,
		&verdict.Outcome, &verdict.Reasons, &firstClaim, &complete, &verdict.Run)
	verdict.FirstClaim = time.Duration(firstClaim) * time.Millisecond
	verdict.Complete = time.Duration(complete) * time.Millisecond
	return verdict, err
}
