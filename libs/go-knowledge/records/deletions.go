// Deletions, and what they leave.

package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// numbering is the name every change holds that gives a deletion its number.
	numbering = "deletions"

	watermark = "SELECT coalesce(max(sequence), 0) FROM deletion"
	// The number 0 stands for the time before all deletions, so that a missing first one is noticed too.
	unbroken = `WITH whole AS (
  SELECT min(number) AS number FROM (SELECT 0 AS number UNION ALL SELECT sequence FROM deletion) AS known
  WHERE NOT EXISTS (SELECT FROM deletion WHERE sequence = known.number + 1)
)
SELECT coalesce((SELECT deleted FROM deletion JOIN whole ON sequence = number), 'epoch'),
  coalesce(max(sequence) - min(sequence) + 1 - count(*), 0) FROM deletion`

	beginReplay = "UPDATE deletion_replay SET since = least(since, $1) RETURNING since"
	endReplay   = "UPDATE deletion_replay SET since = NULL"

	deletions = `SELECT sequence, object, reason, coalesce(request::text, ''), deleted, evidence,
  ARRAY(SELECT DISTINCT derivative.id::text FROM derivative
    JOIN derivative_input ON derivative_input.derivative = derivative.id
    WHERE derivative_input.object = deletion.object AND kind = 'statement' ORDER BY 1)
FROM deletion WHERE `
	afterNumber = deletions + "sequence > $1 ORDER BY sequence LIMIT $2"
	ofObjects   = deletions + "object = ANY($1::uuid[]) ORDER BY sequence"
	ofItem      = deletions + `object IN (
  SELECT id FROM object WHERE deletion IS NOT NULL AND source = $1 AND name_hash = $2)
ORDER BY sequence DESC LIMIT 1`
	areas  = "SELECT id, area FROM object WHERE id = ANY($1::uuid[])"
	erased = `SELECT EXISTS (SELECT FROM object JOIN deletion ON deletion.object = object.id
  JOIN revision ON revision.object = object.id
WHERE object.deletion IS NOT NULL AND source = $1 AND name_hash = $2 AND reason = 'erasure' AND content_hash = $3)`

	saveDeletions = `INSERT INTO deletion (sequence, object, reason, request, deleted, evidence)
SELECT sequence, object, reason, nullif(request, '')::uuid, deleted, evidence
FROM unnest($1::bigint[], $2::uuid[], $3::text[], $4::text[], $5::timestamptz[], $6::text[])
  AS given (sequence, object, reason, request, deleted, evidence)`
	// What is personal goes with the deletion itself: names, readers and the keys of all originals.
	forgetObjects = `UPDATE object SET name = NULL, container = '', deletion = given.sequence
FROM unnest($1::uuid[], $2::bigint[]) AS given (object, sequence)
WHERE object.id = given.object AND deletion IS NULL`
	forgetRights    = "DELETE FROM rights WHERE object = ANY($1::uuid[])"
	forgetRevisions = "UPDATE revision SET key = '', wrapped = '', description = '' WHERE object = ANY($1::uuid[])"
)

// Watermark returns the number of the last deletion, or 0.
func (d *Database) Watermark(ctx context.Context) (last int64, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, watermark).Scan(&last)
	})
	return last, err
}

// LastDeletion returns the number of the last deletion for a change that is going to delete something. It
// is the only one that does until it ends.
func (d *Database) LastDeletion(ctx context.Context) (last int64, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lock(ctx, tx, numbering); err != nil {
			return err
		}
		return tx.QueryRow(ctx, watermark).Scan(&last)
	})
	return last, err
}

// Unbroken returns when the last deletion was up to which no number is missing, and how many numbers are
// missing between the first and the last one.
func (d *Database) Unbroken(ctx context.Context) (until time.Time, missing int64, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, unbroken).Scan(&until, &missing)
	})
	return until, missing, err
}

// BeginReplay returns since when a unit has to compare the deletions with the evidence chain: the last one up to
// which no number is missing, or an earlier one if a unit has begun there and not finished.
func (d *Database) BeginReplay(ctx context.Context) (since time.Time, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		until, _, err := d.Unbroken(ctx)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, beginReplay, until).Scan(&since)
	})
	return since, err
}

// EndReplay notes that everything the evidence chain knows is deleted here. Whatever another unit still does then
// was done already.
func (d *Database) EndReplay(ctx context.Context) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, endReplay)
		return err
	})
}

// Deletions returns the next deletions after a number, in their order.
func (d *Database) Deletions(ctx context.Context, after int64, limit int) ([]knowledge.Deletion, error) {
	return d.deletions(ctx, afterNumber, after, limit)
}

// Deleted returns the deletions of those of the objects that are deleted.
func (d *Database) Deleted(ctx context.Context, objects []wire.ID) ([]knowledge.Deletion, error) {
	return d.deletions(ctx, ofObjects, convert[string](objects))
}

// DeletionOf returns the last deletion of an item, or nil.
func (d *Database) DeletionOf(ctx context.Context, source wire.ID, name string) (*knowledge.Deletion, error) {
	found, err := d.deletions(ctx, ofItem, string(source), hashOf(name))
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// deletions returns the deletions that a query finds.
func (d *Database) deletions(
	ctx context.Context, query string, arguments ...any,
) (found []knowledge.Deletion, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, query, arguments...)
		found, err = pgx.CollectRows(rows, readDeletion)
		return err
	})
	return found, err
}

// Areas returns the area of each of these objects, also of one that is deleted. What nobody knows is
// missing.
func (d *Database) Areas(ctx context.Context, objects []wire.ID) (map[wire.ID]wire.Area, error) {
	found := map[wire.ID]wire.Area{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var object wire.ID
		var area wire.Area
		rows, _ := tx.Query(ctx, areas, convert[string](objects))
		_, err := pgx.ForEachRow(rows, []any{&object, &area}, func() error {
			found[object] = area
			return nil
		})
		return err
	})
	return found, err
}

// Erased reports whether this content of an item was erased here before.
func (d *Database) Erased(ctx context.Context, source wire.ID, name string, content wire.Hash) (was bool, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, erased, string(source), hashOf(name), string(content)).Scan(&was)
	})
	return was, err
}

// Delete enters deletions into the log, all or none; no object can be deleted twice. The names of the
// objects, their readers and the keys of their originals are gone with this change, and what was made from
// them is invalid; the work Remove takes them out of the other stores. Unless the source itself has deleted
// an object, the texts of the statements that rest on it are gone as well. After a restore the log can also
// get deletions of objects that the database does not know.
func (d *Database) Delete(ctx context.Context, deletions ...knowledge.Deletion) error {
	count := len(deletions)
	numbers, times := make([]int64, count), make([]time.Time, count)
	objects, reasons := make([]string, count), make([]string, count)
	requests, places := make([]string, count), make([]string, count)
	for index, each := range deletions {
		numbers[index], times[index] = each.Sequence, each.Time
		objects[index], reasons[index] = string(each.Object), string(each.Reason)
		requests[index], places[index] = string(each.Request), each.Evidence.Form()
	}
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveDeletions, numbers, objects, reasons, requests, times, places)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, forgetObjects, objects, numbers); err != nil {
			return err
		}
		for _, step := range []string{
			forgetRights, forgetRevisions, forgetTexts, invalidateMade, orderRemoval, forgetWork,
		} {
			if _, err := tx.Exec(ctx, step, objects); err != nil {
				return err
			}
		}
		return nil
	})
}

// readDeletion reads a row of the query deletions.
func readDeletion(row pgx.CollectableRow) (deletion knowledge.Deletion, err error) {
	var request, evidence string
	var statements []string
	err = row.Scan(&deletion.Sequence, &deletion.Object, &deletion.Reason, &request, &deletion.Time, &evidence,
		&statements)
	if err != nil {
		return deletion, err
	}
	deletion.Request, deletion.Statements = wire.ID(request), convert[wire.ID](statements)
	deletion.Evidence, err = wire.ParseEvidenceRef(evidence)
	return deletion, err
}
