// Derivatives, the passages in the indexes, and what is left of a deleted object.

package records

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	generations     = "SELECT area, number, model, dimensions FROM generation WHERE "
	active          = generations + "area = $1 AND state = 'active'"
	firstGeneration = "INSERT INTO generation (area, number, state) VALUES ($1, 1, 'active') ON CONFLICT DO NOTHING"

	derivatives = `SELECT id, kind, area, generation, generator, complete, evidence,
  (SELECT array_agg(object::text ORDER BY object, revision) FROM derivative_input WHERE derivative = id),
  (SELECT array_agg(revision ORDER BY object, revision) FROM derivative_input WHERE derivative = id)
FROM derivative WHERE valid AND id IN (SELECT derivative FROM derivative_input WHERE object = $1) ORDER BY id`
	invalidateMade = `UPDATE derivative SET valid = false
WHERE valid AND id IN (SELECT derivative FROM derivative_input WHERE object = ANY($1::uuid[]))`
	forgetSame = `DELETE FROM derivative WHERE kind = $1 AND area = $2 AND generation = $3
  AND id IN (SELECT derivative FROM derivative_input WHERE object = $4 AND revision = $5)`
	saveDerivative = `INSERT INTO derivative (id, kind, area, generation, generator, complete, evidence)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
	saveInputs = `INSERT INTO derivative_input (derivative, object, revision)
SELECT $1::uuid, object, revision FROM unnest($2::uuid[], $3::integer[]) AS given (object, revision)`

	replacePassages = `UPDATE passage SET state = 'replaced'
WHERE object = $1 AND generation = $2 AND state = 'current' AND id <> ALL($3::uuid[])`
	savePassages = `INSERT INTO passage (id, generation, object, revision, position, starts, ends, page, language,
  hash, state)
SELECT id, $1::integer, $2::uuid, $3::integer, position, starts, ends, page, language, hash, 'current'
FROM unnest($4::uuid[], $5::integer[], $6::integer[], $7::integer[], $8::integer[], $9::text[], $10::text[])
  AS given (id, position, starts, ends, page, language, hash)
ON CONFLICT (id, generation) DO UPDATE SET position = excluded.position, page = excluded.page,
  language = excluded.language, state = excluded.state`
	replaced = "SELECT id FROM passage WHERE object = $1 AND generation = $2 AND state = 'replaced' ORDER BY id"
	retire   = `UPDATE passage SET state = 'retired'
WHERE object = $1 AND generation = $2 AND state = 'replaced' AND id = ANY($3::uuid[])`

	// After a restore nobody knows the area of an object that came after the backup, so it can be everywhere.
	partitions = generations + `area = coalesce(
  (SELECT area FROM object WHERE id = $1), (SELECT area FROM statement WHERE id = $1), area) ORDER BY area, number`
	places         = "SELECT place FROM revision WHERE object = $1 AND place <> '' ORDER BY number"
	forgetPlaces   = "UPDATE revision SET place = '' WHERE object = $1"
	forgetPassages = "DELETE FROM passage WHERE object = $1"
)

// Partition returns the indexes that an area uses. The generation is 0 as long as nothing of the area is
// in an index.
func (d *Database) Partition(ctx context.Context, area wire.Area) (knowledge.Partition, error) {
	found := knowledge.Partition{Area: area}
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, active, string(area))
		used, err := one(pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[knowledge.Partition]))
		if used != nil {
			found = *used
		}
		return err
	})
	return found, err
}

// Begin returns the indexes that an area uses, and gives it the first generation when it has none.
func (d *Database) Begin(ctx context.Context, area wire.Area) (found knowledge.Partition, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, firstGeneration, string(area)); err != nil {
			return err
		}
		found, err = d.Partition(ctx, area)
		return err
	})
	return found, err
}

// Derivatives returns the valid derivatives that were made from an object, alone or with others.
func (d *Database) Derivatives(ctx context.Context, object wire.ID) (found []knowledge.Derivative, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, derivatives, string(object))
		found, err = pgx.CollectRows(rows, readDerivative)
		return err
	})
	return found, err
}

// SaveText saves what the full-text index holds of a revision. It takes the place of every passage that
// the object had there before, and of the derivative that was made from the same revision. A revision
// without text has neither a derivative nor passages.
func (d *Database) SaveText(
	ctx context.Context, in knowledge.Partition, of knowledge.Input, made *knowledge.Derivative,
	passages []knowledge.Passage,
) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, forgetSame, string(knowledge.FulltextIndex), string(in.Area), in.Generation,
			string(of.Object), of.Revision)
		if err != nil {
			return err
		}
		if made != nil {
			if err := addDerivative(ctx, tx, *made); err != nil {
				return err
			}
		}
		return addPassages(ctx, tx, in, of, passages)
	})
}

// addDerivative adds a derivative with its inputs.
func addDerivative(ctx context.Context, tx pgx.Tx, made knowledge.Derivative) error {
	_, err := tx.Exec(ctx, saveDerivative, string(made.ID), string(made.Kind), string(made.Partition.Area),
		made.Partition.Generation, made.Generator, made.Complete, made.Evidence.Form())
	if err != nil {
		return err
	}
	objects, revisions := make([]string, len(made.Inputs)), make([]int, len(made.Inputs))
	for index, input := range made.Inputs {
		objects[index], revisions[index] = string(input.Object), input.Revision
	}
	_, err = tx.Exec(ctx, saveInputs, string(made.ID), objects, revisions)
	return err
}

// addPassages adds the passages of a revision. The others of the object are replaced.
func addPassages(
	ctx context.Context, tx pgx.Tx, in knowledge.Partition, of knowledge.Input, passages []knowledge.Passage,
) error {
	count := len(passages)
	ids, languages, hashes := make([]string, count), make([]string, count), make([]string, count)
	positions, starts, ends, pages := make([]int, count), make([]int, count), make([]int, count), make([]int, count)
	for index, passage := range passages {
		hash, err := passage.Hash()
		if err != nil {
			return err
		}
		ids[index], languages[index], hashes[index] = string(passage.ID), passage.Language, string(hash)
		positions[index], pages[index] = passage.Position, passage.Page
		starts[index], ends[index] = passage.Start, passage.End
	}
	if _, err := tx.Exec(ctx, replacePassages, string(of.Object), in.Generation, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, savePassages, in.Generation, string(of.Object), of.Revision, ids, positions, starts,
		ends, pages, languages, hashes)
	return err
}

// Replaced returns the passages of an object that others have replaced, but that searches still find.
func (d *Database) Replaced(ctx context.Context, in knowledge.Partition, object wire.ID) (ids []wire.ID, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, replaced, string(object), in.Generation)
		ids, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return ids, err
}

// Retire notes that searches do not find these passages any more.
func (d *Database) Retire(ctx context.Context, in knowledge.Partition, object wire.ID, passages []wire.ID) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, retire, string(object), in.Generation, convert[string](passages))
		return err
	})
}

// Remains returns where something of a deleted object, or of a statement that has ended, can be left.
func (d *Database) Remains(ctx context.Context, object wire.ID) (left knowledge.Remains, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, partitions, string(object))
		if left.Partitions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[knowledge.Partition]); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, places, string(object))
		left.Places, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	return left, err
}

// Removed notes that nothing of a deleted object is left in the other stores.
func (d *Database) Removed(ctx context.Context, object wire.ID) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, forget := range []string{forgetPlaces, forgetPassages} {
			if _, err := tx.Exec(ctx, forget, string(object)); err != nil {
				return err
			}
		}
		return nil
	})
}

// readDerivative reads a row of the query derivatives.
func readDerivative(row pgx.CollectableRow) (made knowledge.Derivative, err error) {
	var evidence string
	var objects []string
	var revisions []int
	err = row.Scan(&made.ID, &made.Kind, &made.Partition.Area, &made.Partition.Generation, &made.Generator,
		&made.Complete, &evidence, &objects, &revisions)
	if err != nil {
		return made, err
	}
	for index, object := range objects {
		made.Inputs = append(made.Inputs, knowledge.Input{Object: wire.ID(object), Revision: revisions[index]})
	}
	made.Evidence, err = wire.ParseEvidenceRef(evidence)
	return made, err
}
