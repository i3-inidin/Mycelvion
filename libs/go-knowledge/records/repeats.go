// The work of one area, as its administrators see it, and work that was given up and is ordered again.

package records

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Work about something that a restored database does not know is in no area.
	workOfArea = ` FROM job LEFT JOIN object ON object.id = job.object LEFT JOIN statement ON statement.id = job.object
WHERE coalesce(object.area, statement.area) = $1`
	pendingOfArea = `SELECT kind, count(*) FILTER (WHERE NOT given_up AND NOT refused),
  count(*) FILTER (WHERE refused), count(*) FILTER (WHERE given_up)` + workOfArea + " GROUP BY kind"
	givenUp = `SELECT kind, coalesce(object.source::text, ''), coalesce(statement.space, ''), failure, count(*)` +
		workOfArea + " AND given_up GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4"
	repeat = `UPDATE job SET attempts = 0, due = now(), failure = '', given_up = false
WHERE (kind, object, revision) IN (SELECT kind, job.object, job.revision` + workOfArea + ` AND given_up
  AND ($2::text = '' OR kind = $2) AND ($3::text = '' OR object.source::text = $3)
  AND ($4::text = '' OR failure = $4))`
)

// PendingOf returns how much work of every kind is left for an area.
func (d *Database) PendingOf(ctx context.Context, area wire.Area) (map[knowledge.Work]knowledge.Pending, error) {
	return d.count(ctx, pendingOfArea, string(area))
}

// GivenUp returns the work of an area that was given up.
func (d *Database) GivenUp(ctx context.Context, area wire.Area) (found []knowledge.GivenUp, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, givenUp, string(area))
		found, err = pgx.CollectRows(rows, pgx.RowToStructByPos[knowledge.GivenUp])
		return err
	})
	return found, err
}

// Repeat orders work of an area again that was given up, and returns how much it was.
func (d *Database) Repeat(ctx context.Context, area wire.Area, which knowledge.WorkSelection) (count int, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		done, err := tx.Exec(ctx, repeat, string(area), string(which.Work), string(which.Source), which.Reason)
		count = int(done.RowsAffected())
		return err
	})
	return count, err
}
