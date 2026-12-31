// What K09 has about a person, and what was erased for them.

package records

import (
	"cmp"
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// belonging are the objects whose owner is somebody. Rights that are stale name nobody; until the source
	// has said more, the object still belongs to the owner before.
	belonging = `FROM object JOIN rights ON rights.object = object.id
WHERE object.deletion IS NULL AND rights.owner = $1::text AND NOT EXISTS (
  SELECT FROM rights AS newer WHERE newer.object = object.id AND newer.version > rights.version AND NOT newer.stale)`
	// The IDs of both grow with the time, so the oldest comes first.
	personal = `SELECT id, statement, created FROM (
  SELECT object.id, false AS statement, object.created ` + belonging + `
  UNION ALL
  SELECT id, true, created FROM statement WHERE author = $1 OR reviewer = $1 OR $1 = ANY(owners)
) AS found WHERE id > $2 ORDER BY id LIMIT $3`
	owned = "SELECT object.id " + belonging + `
  AND ($2::uuid[] IS NULL OR object.id = ANY($2)) ORDER BY object.id LIMIT $3`

	// The last one is always among them.
	proven = `SELECT evidence FROM (
  SELECT sequence, evidence, row_number() OVER (ORDER BY sequence) AS place, count(*) OVER () AS total
  FROM deletion WHERE request = $1) AS erased
WHERE place < $2 OR place = total ORDER BY sequence`
)

// Personal returns what K09 has about a person, the oldest first, after one of them or from the beginning.
func (d *Database) Personal(
	ctx context.Context, person wire.Pseudonym, after wire.ID, limit int,
) (found []knowledge.Personal, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, personal, string(person), cmp.Or(string(after), before), limit)
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one knowledge.Personal, err error) {
			err = row.Scan(&one.ID, &one.Statement, &one.Created)
			return one, err
		})
		return err
	})
	return found, err
}

// HoldOwned returns objects that belong to a person, and makes the current change the only one of them. It
// returns none only when there are none left.
func (d *Database) HoldOwned(
	ctx context.Context, person wire.Pseudonym, limit int,
) (held []wire.ID, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for {
			found, err := ownedBy(ctx, tx, person, nil, limit)
			if err != nil || len(found) == 0 {
				return err
			}
			if _, err := d.HoldItems(ctx, convert[wire.ID](found)); err != nil {
				return err
			}
			// While this change waited, an object can have been deleted or have got another owner.
			found, err = ownedBy(ctx, tx, person, found, limit)
			if err != nil || len(found) > 0 {
				held = convert[wire.ID](found)
				return err
			}
		}
	})
	return held, err
}

// ownedBy returns the objects that belong to a person; those among some, unless these are nil.
func ownedBy(
	ctx context.Context, tx pgx.Tx, person wire.Pseudonym, among []string, limit int,
) ([]string, error) {
	rows, _ := tx.Query(ctx, owned, string(person), among, limit)
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Proven returns the entries in the evidence chain about what was erased for a request, in their order. If
// there are more than the limit, it returns the first ones and the last one.
func (d *Database) Proven(
	ctx context.Context, request wire.ID, limit int,
) (entries []wire.EvidenceRef, err error) {
	err = d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, proven, string(request), limit)
		entries, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (wire.EvidenceRef, error) {
			var form string
			if err := row.Scan(&form); err != nil {
				return wire.EvidenceRef{}, err
			}
			return wire.ParseEvidenceRef(form)
		})
		return err
	})
	return entries, err
}
