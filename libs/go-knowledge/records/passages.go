// What the metadata know about passages that an index found, and about the objects they belong to.

package records

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	knownPassages = `SELECT id, passage.object, passage.revision, position, starts, ends, page, passage.language, hash,
  state = 'current', modified, media_type
FROM passage JOIN revision ON revision.object = passage.object AND number = passage.revision
WHERE generation = $1 AND id = ANY($2::uuid[])`
	items = object + "id = ANY($1::uuid[])"
	// Rights that nobody has read yet do not say who the readers are.
	lastRights = `SELECT DISTINCT ON (object) object, version, groups, persons, owner, stale, evidence
FROM rights WHERE object = ANY($1::uuid[]) AND NOT stale ORDER BY object, version DESC`
)

// Passages returns what is known about the passages with these IDs. What nobody knows is missing.
func (d *Database) Passages(
	ctx context.Context, in knowledge.Partition, ids []wire.ID,
) (map[wire.ID]knowledge.KnownPassage, error) {
	found := map[wire.ID]knowledge.KnownPassage{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, knownPassages, in.Generation, convert[string](ids))
		known, err := pgx.CollectRows(rows, readKnownPassage)
		for _, each := range known {
			found[each.Passage.ID] = each
		}
		return err
	})
	return found, err
}

// Items returns the objects with these IDs. What is deleted is missing.
func (d *Database) Items(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error) {
	found := map[wire.ID]knowledge.Object{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, items, convert[string](ids))
		objects, err := pgx.CollectRows(rows, readObject)
		for _, each := range objects {
			found[each.ID] = each
		}
		return err
	})
	return found, err
}

// LastRights returns the rights of these objects as somebody read them last. As long as their source has
// reported a change that nobody has read, their version is not the one of the object.
func (d *Database) LastRights(ctx context.Context, objects []wire.ID) (map[wire.ID]knowledge.Rights, error) {
	found := map[wire.ID]knowledge.Rights{}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var object wire.ID
		rows, _ := tx.Query(ctx, lastRights, convert[string](objects))
		_, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (knowledge.Rights, error) {
			rights, err := scanRights(row, &object)
			found[object] = rights
			return rights, err
		})
		return err
	})
	return found, err
}

// readKnownPassage reads a row of the query knownPassages.
func readKnownPassage(row pgx.CollectableRow) (known knowledge.KnownPassage, err error) {
	passage := &known.Passage
	err = row.Scan(&passage.ID, &passage.Object, &passage.Revision, &passage.Position, &passage.Start, &passage.End,
		&passage.Page, &passage.Language, &known.Hash, &known.Current, &known.Modified, &known.MediaType)
	return known, err
}
