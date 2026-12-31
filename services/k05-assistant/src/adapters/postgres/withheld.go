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
	// staysConversation finds no conversation that is just being deleted. Questions, and a person who closes the
	// conversation, do not get into its way, nor it into theirs.
	staysConversation = "SELECT 1 FROM conversation WHERE id = $1 FOR KEY SHARE SKIP LOCKED"

	// lockTurn does not wait: who waits here would stand in front of a deletion that comes later.
	lockTurn       = "SELECT content, withheld::text[] FROM turn WHERE answer = $1 FOR UPDATE SKIP LOCKED"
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
// changes the answer or the list between the entry in the evidence chain and the effect. Another instance leaves
// the answer to this one: it gets deletions.ErrBusy, and sees later that it is done.
//
// K18 opens the key before. Under the lock there is one call of K13 without a repeat, which has two seconds
// (go-trust), far less than an idle transaction may last (go-store: 30 s). An instance does this for one answer at
// a time, so it needs one connection. Whoever reads the conversation or asks in it does not wait at all. What
// deletes it waits, also after the person has closed it, but only for the answers that are locked already, because
// from then on no other answer of it is locked: see stays. That is about two seconds at most, or 30 s when the node
// of an instance vanishes just then, because PostgreSQL ends its transaction only after that.
func (s *Store) Withhold(
	ctx context.Context, conversation, answer wire.ID, decide deletions.Decision,
) error {
	found, err := s.single(ctx, conversation, answer)
	if err != nil || found.lock == nil {
		return err
	}
	if err := s.stays(ctx, conversation); err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		sealed := sealedTurn{answer: answer}
		err := tx.QueryRow(ctx, lockTurn, string(answer)).Scan(&sealed.content, &sealed.withheld)
		if errors.Is(err, pgx.ErrNoRows) {
			return deletions.ErrBusy // Or it was deleted just now; the next attempt sees which.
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

// stays returns deletions.ErrBusy for a conversation that is just being deleted. This is a transaction of its own:
// a lock on the conversation that lasted longer would make the deletion wait at its beginning, and other instances
// could go on locking answers meanwhile.
func (s *Store) stays(ctx context.Context, conversation wire.ID) error {
	found, err := s.change(ctx, staysConversation, string(conversation))
	if err == nil && found == 0 {
		return deletions.ErrBusy
	}
	return err
}

// Withheld implements deletions.Citations.
func (s *Store) Withheld(ctx context.Context) (found deletions.Withheld, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, countWithheld).Scan(&found.Answers, &found.Sources)
	})
	return found, err
}
