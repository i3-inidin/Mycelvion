// What the unit measures for K15 about test runs (K08 LLD 4, step 7).

package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
)

// measureTime is how long a look at the runs may take, because every report waits for it.
const measureTime = 2 * time.Second

const (
	endedLately = `SELECT reason, state, count(*) FROM test_run
WHERE ended > now() - interval '1 day' GROUP BY reason, state`

	// waitingForPeople counts the runs with a case that a person has to decide, and the blocked agents for whose
	// incident nobody has named cases.
	waitingForPeople = `SELECT 'review', '', count(*) FROM test_run WHERE state = 'review'
UNION ALL SELECT 'cases', '', count(*)` + known + "WHERE state = 'cases_pending'"
)

// counted is how many runs of one kind there are.
type counted struct {
	kind, outcome string
	number        int
}

// countedOf reads a number from its row.
func countedOf(row pgx.CollectableRow) (counted, error) {
	var found counted
	err := row.Scan(&found.kind, &found.outcome, &found.number)
	return found, err
}

// Measure sets the levels before every report of the unit. Without an answer of the database K15 gets none of them,
// because an old number looks like the current one.
func (b *Builder) Measure() {
	reporter := b.store.Telemetry()
	ended := reporter.Gauge("test-runs.ended", "{run}", telemetry.Kind, telemetry.Outcome)
	waiting := reporter.Gauge("test-runs.waiting", "{run}", telemetry.Kind)
	reporter.Before(func() {
		ctx, cancel := context.WithTimeout(context.Background(), measureTime)
		defer cancel()
		var ends, needs []counted
		err := b.store.Read(ctx, func(tx pgx.Tx) (err error) {
			if ends, err = all(ctx, tx, countedOf, endedLately); err != nil {
				return err
			}
			needs, err = all(ctx, tx, countedOf, waitingForPeople)
			return err
		})
		ended.Forget()
		waiting.Forget()
		if err != nil {
			return
		}
		for _, each := range ends {
			ended.Set(float64(each.number), each.kind, each.outcome)
		}
		for _, each := range needs {
			waiting.Set(float64(each.number), each.kind)
		}
	})
}
