// The comparison of the indexes with the metadata: whose turn it is, and what the metadata do not know.

package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	takeComparison = `UPDATE generation SET compare_due = now() + make_interval(secs => $1)
WHERE (area, number) = (SELECT area, number FROM generation WHERE compare_due <= now()
  ORDER BY compare_due LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING area, number, model, dimensions`
	endComparison = `UPDATE generation SET compare_due = now() + make_interval(secs => $3)
WHERE area = $1 AND number = $2`

	// As long as there is work on an object, somebody can still be writing, or its removal waits already.
	removeStrays = `INSERT INTO job (kind, object, revision)
SELECT 'remove', given, 0 FROM unnest($1::uuid[]) AS given
WHERE NOT EXISTS (SELECT FROM object WHERE id = given AND deletion IS NULL)
  AND NOT EXISTS (SELECT FROM statement WHERE id = given AND status NOT IN ('invalid', 'rejected'))
  AND NOT EXISTS (SELECT FROM job WHERE object = given)
ON CONFLICT DO NOTHING`
)

// TakeComparison gives out the generation whose indexes have waited longest for their comparison, or nil. Nobody
// else gets it until the time is over.
func (d *Database) TakeComparison(
	ctx context.Context, lease time.Duration,
) (found *knowledge.Partition, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, takeComparison, lease.Seconds())
		found, err = one(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[knowledge.Partition]))
		return err
	})
	return found, err
}

// EndComparison notes when the indexes of a generation are to be compared again.
func (d *Database) EndComparison(ctx context.Context, of knowledge.Partition, pause time.Duration) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, endComparison, string(of.Area), of.Generation, pause.Seconds())
		return err
	})
}

// RemoveStrays orders the removal of those of the IDs from an index that belong to no object and to no statement in
// force, and returns how many they were. An index gets nothing before the metadata know its object, so whoever
// reads the index first and asks then never takes something new for a stray.
func (d *Database) RemoveStrays(ctx context.Context, ids []wire.ID) (count int, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		done, err := tx.Exec(ctx, removeStrays, convert[string](ids))
		count = int(done.RowsAffected())
		return err
	})
	return count, err
}
