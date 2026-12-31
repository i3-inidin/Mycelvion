// Whether objects and statements can still be cited.

package records

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// standings looks for a deletion first: after a restore the log can have one of an object that the database
// does not know.
const standings = `SELECT given::text, EXISTS (SELECT FROM deletion WHERE object = given),
  EXISTS (SELECT FROM object WHERE id = given), coalesce((SELECT status FROM statement WHERE id = given), '')
FROM unnest($1::uuid[]) AS given`

// Standings returns for each of these IDs whether somebody can still cite what it stands for.
func (d *Database) Standings(ctx context.Context, ids []wire.ID) (map[wire.ID]knowledge.Standing, error) {
	found := make(map[wire.ID]knowledge.Standing, len(ids))
	err := d.read(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var id wire.ID
		var deleted, object bool
		var status knowledge.Status
		rows, _ := tx.Query(ctx, standings, convert[string](ids))
		_, err := pgx.ForEachRow(rows, []any{&id, &deleted, &object, &status}, func() error {
			switch {
			case deleted:
				found[id] = knowledge.Deleted
			case object || status.InForce():
				found[id] = knowledge.InForce
			case status != "":
				found[id] = knowledge.Ended
			default:
				found[id] = knowledge.Unknown
			}
			return nil
		})
		return err
	})
	return found, err
}
