// Counting runs for the reports (K12 LLD 4.1).

package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

// countRuns counts what K05 and K06 have recorded: the other components see parts of the same runs. The
// people come along as year and hash, but no more than the last parameter.
const countRuns = `SELECT task, value, count(DISTINCT coalesce(run, id)), bool_or(personal),
  coalesce((array_agg(DISTINCT year || '/' || encode(principal, 'hex'))
    FILTER (WHERE personal AND principal IS NOT NULL))[1:$4], '{}')
FROM record, LATERAL (%s) AS each (value)
WHERE area = $1 AND recorded >= $2 AND recorded < $3 AND sender IN ('k05', 'k06')
GROUP BY task, value`

// valuesOf finds the values under which a record counts.
var valuesOf = map[string]string{
	reports.Outcome:  "SELECT CASE ending WHEN '' THEN 'unknown' ELSE ending END",
	reports.Source:   "SELECT unnest(sources)",
	reports.Feedback: "SELECT class FROM feedback WHERE feedback.record = record.id AND latest",
}

// Rows counts the runs of an area in a period, with at most so many of the people behind each row.
func (s *Store) Rows(
	ctx context.Context, area wire.Area, by string, period reports.Period, people int,
) (counted []reports.Row, err error) {
	statement := fmt.Sprintf(countRuns, valuesOf[by])
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, string(area), period.From, period.Until, people)
		if err != nil {
			return err
		}
		counted, err = pgx.CollectRows(rows, pgx.RowToStructByPos[reports.Row])
		return err
	})
	return counted, err
}
