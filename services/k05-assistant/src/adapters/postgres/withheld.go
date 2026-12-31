// What is held back because K09 does not know its source (K05 LLD 3.4). The answers themselves stay as they are.

package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

const (
	selectCited = `SELECT conversation::text, answer::text, originals::text[], withheld::text[] FROM turn
WHERE answer > $1 AND originals <> '{}' ORDER BY answer LIMIT $2`
	lockTurn       = "SELECT content, withheld::text[] FROM turn WHERE answer = $1 FOR UPDATE"
	updateWithheld = "UPDATE turn SET withheld = coalesce($2::text[], '{}')::uuid[] WHERE answer = $1"
	// countWithheld counts only what the answer still cites. An instance of an older version takes something out
	// of an answer without looking at this list.
	countWithheld = `SELECT count(DISTINCT answer), count(DISTINCT source)
FROM turn, unnest(withheld) AS source WHERE withheld <> '{}' AND source = ANY (originals)`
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

// Withhold implements deletions.Citations. The turn is locked while the decision is made and proven, so nobody
// changes the answer or the list between the entry in the evidence chain and the effect, and another instance
// sees that it is done already.
func (s *Store) Withhold(
	ctx context.Context, conversation, answer wire.ID, decide deletions.Decision,
) error {
	found, err := s.single(ctx, conversation, answer)
	if err != nil || found.lock == nil {
		return err
	}
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		sealed := sealedTurn{answer: answer}
		err := tx.QueryRow(ctx, lockTurn, string(answer)).Scan(&sealed.content, &sealed.withheld)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // The conversation was deleted meanwhile.
		}
		if err != nil {
			return err
		}
		turns, err := found.lock.openWhole([]sealedTurn{sealed})
		if err != nil {
			return err
		}
		before := identifiers(sealed.withheld)
		next, err := decide(turns[0].Answer, before)
		if err != nil || slices.Equal(next, before) {
			return err
		}
		_, err = tx.Exec(ctx, updateWithheld, string(answer), texts(next))
		return err
	})
}

// Withheld implements deletions.Citations.
func (s *Store) Withheld(ctx context.Context) (found deletions.Withheld, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, countWithheld).Scan(&found.Answers, &found.Sources)
	})
	return found, err
}
