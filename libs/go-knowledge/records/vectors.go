// Vectors: the model they come from, and which objects have some.

package records

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	chooseModel = `UPDATE generation SET model = $3, dimensions = $4
WHERE area = $1 AND number = $2 AND model = ''`
	chosenModel   = generations + "area = $1 AND number = $2"
	forgetVectors = `DELETE FROM derivative WHERE kind = 'vector' AND area = $1 AND generation = $2
  AND id IN (SELECT derivative FROM derivative_input WHERE object = $3)`
)

// ChooseModel notes the model of a generation that has none, and returns the generation with the model that
// it has now. The first choice stays: vectors of two models cannot be compared.
func (d *Database) ChooseModel(
	ctx context.Context, in knowledge.Partition,
) (chosen knowledge.Partition, err error) {
	err = d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, chooseModel, string(in.Area), in.Generation, in.Model, in.Dimensions); err != nil {
			return err
		}
		rows, _ := tx.Query(ctx, chosenModel, string(in.Area), in.Generation)
		chosen, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[knowledge.Partition])
		return err
	})
	return chosen, err
}

// SaveVectors saves which vectors an object has. They take the place of all it had before; nil means that
// it has none.
func (d *Database) SaveVectors(
	ctx context.Context, in knowledge.Partition, object wire.ID, made *knowledge.Derivative,
) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, forgetVectors, string(in.Area), in.Generation, string(object))
		if err != nil || made == nil {
			return err
		}
		return addDerivative(ctx, tx, *made)
	})
}
