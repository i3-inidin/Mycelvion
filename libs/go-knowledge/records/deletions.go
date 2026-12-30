// Deletions, and the work that waits for objects.

package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// numbering is the name every change holds that gives a deletion its number.
	numbering = "deletions"

	watermark    = "SELECT coalesce(max(sequence), 0) FROM deletion"
	deletions    = "SELECT sequence, object, reason, coalesce(request::text, ''), deleted, evidence FROM deletion "
	saveDeletion = `INSERT INTO deletion (sequence, object, reason, request, deleted, evidence)
VALUES ($1, $2, $3, nullif($4, '')::uuid, $5, $6)`

	ofItem = `WHERE object IN (SELECT id FROM object WHERE deletion IS NOT NULL AND source = $1 AND name_hash = $2)
ORDER BY sequence DESC LIMIT 1`
	erased = `SELECT EXISTS (SELECT FROM object JOIN deletion ON deletion.object = object.id
  JOIN revision ON revision.object = object.id
WHERE object.deletion IS NOT NULL AND source = $1 AND name_hash = $2 AND reason = 'erasure' AND content_hash = $3)`

	// What is personal goes with the deletion itself: names, readers and the keys of all originals.
	forgetObject   = "UPDATE object SET name = NULL, container = '', deletion = $2 WHERE id = $1 AND deletion IS NULL"
	forgetRights   = "DELETE FROM rights WHERE object = $1"
	forgetRevision = "UPDATE revision SET key = '', wrapped = '', description = '' WHERE object = $1"
	forgetWork     = "DELETE FROM job WHERE object = $1"

	// Work that is added again starts anew, also when somebody works on it at the moment.
	order = `INSERT INTO job (kind, object, revision) VALUES ($1, $2, $3)
ON CONFLICT (kind, object, revision) DO UPDATE SET attempts = 0, due = now(), ticket = NULL, failure = '',
  given_up = false, created = now()`
	backlog = "SELECT count(*) FROM (SELECT FROM job WHERE NOT given_up LIMIT $1) AS waiting"
)

// errGone is returned for the deletion of an object that is deleted already.
var errGone = errors.New("the object is deleted already")

// LastDeletion returns the number of the last deletion, or 0. The current change is the only one that
// adds a deletion until it ends.
func (d *Database) LastDeletion(ctx context.Context) (last int64, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lock(ctx, tx, numbering); err != nil {
			return err
		}
		return tx.QueryRow(ctx, watermark).Scan(&last)
	})
	return last, err
}

// DeletionOf returns the last deletion of an item, or nil.
func (d *Database) DeletionOf(
	ctx context.Context, source wire.ID, name string,
) (found *knowledge.Deletion, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, deletions+ofItem, string(source), hashOf(name))
		found, err = one(pgx.CollectExactlyOneRow(rows, readDeletion))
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

// Delete deletes an object that is there. Its name, its readers and the keys of its originals are gone
// with this change; the work Remove takes it out of the other stores.
func (d *Database) Delete(ctx context.Context, deletion knowledge.Deletion) error {
	id := string(deletion.Object)
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveDeletion, deletion.Sequence, id, string(deletion.Reason), string(deletion.Request),
			deletion.Time, deletion.Evidence.Form())
		if err != nil {
			return err
		}
		marked, err := tx.Exec(ctx, forgetObject, id, deletion.Sequence)
		if err != nil {
			return err
		}
		if marked.RowsAffected() == 0 {
			return errGone
		}
		for _, forget := range []string{forgetRights, forgetRevision, forgetWork} {
			if _, err := tx.Exec(ctx, forget, id); err != nil {
				return err
			}
		}
		return d.Order(ctx, knowledge.Remove, deletion.Object, 0)
	})
}

// Order adds work for a revision of an object; 0 stands for the whole object.
func (d *Database) Order(ctx context.Context, work knowledge.Work, object wire.ID, revision int) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, order, string(work), string(object), revision)
		return err
	})
}

// Backlog returns how much work waits, but counts no further than the bound.
func (d *Database) Backlog(ctx context.Context, bound int) (waiting int, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, backlog, bound).Scan(&waiting)
	})
	return waiting, err
}

// readDeletion reads a row of the query deletions.
func readDeletion(row pgx.CollectableRow) (deletion knowledge.Deletion, err error) {
	var request, evidence string
	err = row.Scan(&deletion.Sequence, &deletion.Object, &deletion.Reason, &request, &deletion.Time, &evidence)
	if err != nil {
		return deletion, err
	}
	deletion.Request = wire.ID(request)
	deletion.Evidence, err = wire.ParseEvidenceRef(evidence)
	return deletion, err
}
