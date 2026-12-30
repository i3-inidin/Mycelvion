// Usage for reports (K16 LLD 4).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/reports"
)

// usageParts adds up the usage of an area by span and by the attributes that a report divides. Of the
// people behind a part, only as many as a row needs leave the database.
const usageParts = `SELECT width_bucket(at, $4::timestamptz[]) - 1,
  CASE WHEN $5 THEN groups ELSE '{}' END, CASE WHEN $6 THEN task ELSE '' END,
  CASE WHEN $7 THEN model ELSE '' END, CASE WHEN $8 THEN agent ELSE '' END,
  coalesce((array_agg(DISTINCT principal) FILTER (WHERE personal))[1:$9], '{}'),
  sum(cost)::bigint, sum(calls)::bigint, sum(input_tokens)::bigint, sum(output_tokens)::bigint
FROM usage WHERE area = $1 AND at >= $2 AND at < $3
GROUP BY 1, 2, 3, 4, 5 ORDER BY 1, 3, 2, 4, 5`

// Usage returns the usage that a report is about, in the parts it needs.
func (l *Ledger) Usage(ctx context.Context, report reports.Report) ([]reports.Part, error) {
	spans := report.Spans()
	starts := make([]time.Time, len(spans))
	for index, span := range spans {
		starts[index] = span.Start
	}
	var parts []reports.Part
	err := l.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, usageParts, string(report.Area), report.Days.Start, report.Days.End, starts,
			report.Divides(reports.Group), report.Divides(reports.Task),
			report.Divides(reports.Model), report.Divides(reports.Agent), int(report.Least))
		if err != nil {
			return err
		}
		parts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (reports.Part, error) {
			var part reports.Part
			err := row.Scan(&part.Span, &part.Groups, &part.Task, &part.Model, &part.Agent, &part.People,
				&part.Cost, &part.Calls, &part.Input, &part.Output)
			return part, err
		})
		return err
	})
	return parts, err
}
