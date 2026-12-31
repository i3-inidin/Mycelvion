// What is held back because K09 does not know its source (K05 LLD 3.4). The answers themselves stay as they are.

package postgres

import (
	"cmp"
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

const (
	selectCited = `SELECT conversation::text, answer::text, originals::text[], withheld::text[] FROM turn
WHERE answer > $1 AND originals <> '{}' ORDER BY answer LIMIT $2`
	// updateWithheld changes nothing when the answer was changed meanwhile. The next comparison sees it as it
	// is then.
	updateWithheld = `UPDATE turn SET withheld = coalesce($3::text[], '{}')::uuid[]
WHERE answer = $1 AND content = $2`
	countWithheld = `SELECT count(DISTINCT answer), count(DISTINCT source)
FROM turn, unnest(withheld) AS source WHERE withheld <> '{}'`
)

// Cited implements deletions.Citations.
func (s *Store) Cited(ctx context.Context, after wire.ID, most int) ([]deletions.Quoting, error) {
	var found []deletions.Quoting
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectCited, cmp.Or(string(after), lowest), most)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(from pgx.CollectableRow) (deletions.Quoting, error) {
			var each deletions.Quoting
			var sources, withheld []string
			err := from.Scan(&each.Conversation, &each.Answer, &sources, &withheld)
			each.Sources, each.Withheld = identifiers(sources), identifiers(withheld)
			return each, err
		})
		return err
	})
	return found, err
}

// Withhold implements deletions.Citations.
func (s *Store) Withhold(
	ctx context.Context, which deletions.Quoting, sources []wire.ID, prove func(answers.Answer) error,
) error {
	found, err := s.single(ctx, which.Conversation, which.Answer)
	if err != nil || found.lock == nil {
		return err
	}
	if err := prove(found.answer); err != nil {
		return err
	}
	_, err = s.change(ctx, updateWithheld, string(which.Answer), found.content, texts(sources))
	return err
}

// Withheld implements deletions.Citations.
func (s *Store) Withheld(ctx context.Context) (found deletions.Withheld, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, countWithheld).Scan(&found.Answers, &found.Sources)
	})
	return found, err
}
