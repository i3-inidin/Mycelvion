// Items of sources: objects, their revisions and their rights.

package records

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// object finds an object that is not deleted.
	object = `SELECT id, source, area, name, container, label, external_author, revision, rights, described,
  confirmed, evidence FROM object WHERE deletion IS NULL AND `
	saveObject = `INSERT INTO object (id, source, area, name, name_hash, container, label, external_author,
  revision, rights, described, confirmed, evidence) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (id) DO UPDATE SET container = excluded.container, label = excluded.label,
  external_author = excluded.external_author, revision = excluded.revision, rights = excluded.rights,
  described = excluded.described, confirmed = excluded.confirmed, evidence = excluded.evidence`

	held = `SELECT object.id, object.name, revision.source_version FROM object
  JOIN revision ON revision.object = object.id AND revision.number = object.revision
WHERE object.source = $1 AND object.deletion IS NULL AND object.id > $2 ORDER BY object.id LIMIT $3`
	// before comes before every object.
	before = "00000000-0000-0000-0000-000000000000"

	revision = `SELECT object, number, content_hash, size, media_type, language, source_version, modified, place, key,
  wrapped, description, evidence FROM revision WHERE object = $1 AND number = $2`
	// What was once stored of the content stays as it is.
	saveRevision = `INSERT INTO revision (object, number, content_hash, size, media_type, language, source_version,
  modified, place, key, wrapped, description, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (object, number) DO UPDATE SET media_type = excluded.media_type, language = excluded.language,
  source_version = excluded.source_version, modified = excluded.modified, description = excluded.description,
  evidence = excluded.evidence`

	rights = `SELECT version, groups, persons, owner, stale, evidence FROM rights WHERE object = $1 AND version = $2`
	// A version of the rights is never overwritten.
	saveRights = `INSERT INTO rights (object, version, groups, persons, owner, stale, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
)

// Hold makes the current change the only one of an item until it ends.
func (d *Database) Hold(ctx context.Context, source wire.ID, name string) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return lock(ctx, tx, "item/"+string(source)+"/"+name)
	})
}

// HoldItems does the same for several objects, and returns those that are not deleted. Everybody takes them
// in the same order, so nobody waits for somebody who waits in turn.
func (d *Database) HoldItems(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Object, error) {
	there, err := d.Items(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range slices.Sorted(maps.Keys(there)) {
		if err := d.Hold(ctx, there[id].Source, there[id].Name); err != nil {
			return nil, err
		}
	}
	// Somebody else can have deleted one of them while this change waited.
	return d.Items(ctx, ids)
}

// Object returns the object of an item, or nil when there is none or it is deleted.
func (d *Database) Object(ctx context.Context, source wire.ID, name string) (found *knowledge.Object, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, object+"source = $1 AND name_hash = $2", string(source), hashOf(name))
		found, err = one(pgx.CollectExactlyOneRow(rows, readObject))
		return err
	})
	return found, err
}

// Item returns an object that is not deleted, or nil.
func (d *Database) Item(ctx context.Context, id wire.ID) (found *knowledge.Object, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, object+"id = $1", string(id))
		found, err = one(pgx.CollectExactlyOneRow(rows, readObject))
		return err
	})
	return found, err
}

// Held returns the next items of a source in the order of their objects, after one of them or from the
// beginning.
func (d *Database) Held(ctx context.Context, source, after wire.ID, limit int) (found []knowledge.Held, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, held, string(source), cmp.Or(string(after), before), limit)
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (item knowledge.Held, err error) {
			err = row.Scan(&item.Object, &item.Name, &item.SourceVersion)
			return item, err
		})
		return err
	})
	return found, err
}

// SaveObject creates an object, or changes what can change about it.
func (d *Database) SaveObject(ctx context.Context, object knowledge.Object) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveObject, string(object.ID), string(object.Source), string(object.Area), object.Name,
			hashOf(object.Name), object.Container, object.Label, object.ExternalAuthor, object.Revision,
			object.Rights, string(object.Described), object.Confirmed, object.Evidence.Form())
		return err
	})
}

// Revision returns a revision of an object, or nil.
func (d *Database) Revision(ctx context.Context, object wire.ID, number int) (found *knowledge.Revision, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, revision, string(object), number)
		found, err = one(pgx.CollectExactlyOneRow(rows, readRevision))
		return err
	})
	return found, err
}

// SaveRevision creates a revision. Of one that exists it changes only what the source says about the
// content, never the content itself.
func (d *Database) SaveRevision(ctx context.Context, revision knowledge.Revision) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveRevision, string(revision.Object), revision.Number, string(revision.Content),
			revision.Size, revision.MediaType, revision.Language, revision.SourceVersion, revision.Modified,
			revision.Place, string(revision.Key), revision.Wrapped, revision.Description, revision.Evidence.Form())
		return err
	})
}

// Rights returns a version of the rights of an object, or nil.
func (d *Database) Rights(ctx context.Context, object wire.ID, version int) (found *knowledge.Rights, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, rights, string(object), version)
		found, err = one(pgx.CollectExactlyOneRow(rows, readRights))
		return err
	})
	return found, err
}

// SaveRights adds a version of the rights of an object.
func (d *Database) SaveRights(ctx context.Context, object wire.ID, added knowledge.Rights) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, saveRights, string(object), added.Version, list(added.Groups),
			convert[string](added.Persons), string(added.Owner), added.Stale, added.Evidence.Form())
		return err
	})
}

// readObject reads a row of the query object.
func readObject(row pgx.CollectableRow) (object knowledge.Object, err error) {
	var evidence string
	err = row.Scan(&object.ID, &object.Source, &object.Area, &object.Name, &object.Container, &object.Label,
		&object.ExternalAuthor, &object.Revision, &object.Rights, &object.Described, &object.Confirmed, &evidence)
	if err != nil {
		return object, err
	}
	object.Evidence, err = wire.ParseEvidenceRef(evidence)
	return object, err
}

// readRevision reads a row of the query revision.
func readRevision(row pgx.CollectableRow) (revision knowledge.Revision, err error) {
	var key, evidence string
	err = row.Scan(&revision.Object, &revision.Number, &revision.Content, &revision.Size, &revision.MediaType,
		&revision.Language, &revision.SourceVersion, &revision.Modified, &revision.Place, &key, &revision.Wrapped,
		&revision.Description, &evidence)
	if err != nil {
		return revision, err
	}
	revision.Key = wire.KeyRef(key)
	revision.Evidence, err = wire.ParseEvidenceRef(evidence)
	return revision, err
}

// readRights reads a row of the query rights.
func readRights(row pgx.CollectableRow) (knowledge.Rights, error) { return scanRights(row) }

// scanRights reads rights from a row, after the columns before them.
func scanRights(row pgx.CollectableRow, before ...any) (rights knowledge.Rights, err error) {
	var persons []string
	var owner, evidence string
	err = row.Scan(append(before, &rights.Version, &rights.Groups, &persons, &owner, &rights.Stale, &evidence)...)
	if err != nil {
		return rights, err
	}
	rights.Persons, rights.Owner = convert[wire.Pseudonym](persons), wire.Pseudonym(owner)
	rights.Evidence, err = wire.ParseEvidenceRef(evidence)
	return rights, err
}

// hashOf returns the hash under which the name of an item is found. It is all that is left of the name
// after a deletion.
func hashOf(name string) string {
	return string(wire.SHA256([]byte(name)))
}

// convert returns a list of names in another type, and never nil.
func convert[To, From ~string](names []From) []To {
	converted := make([]To, len(names))
	for index, name := range names {
		converted[index] = To(name)
	}
	return converted
}
