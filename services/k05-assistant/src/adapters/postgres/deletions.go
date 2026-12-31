// What nobody can cite any more, and the kept answers that do (K05 LLD 3.4).

package postgres

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

const (
	selectReached = "SELECT reached FROM deletion_log"
	updateReached = "UPDATE deletion_log SET reached = $1"
	deleteDeleted = "DELETE FROM deleted WHERE learnt < $1"
	// insertDeleted counts from now also for what is known: it can be deleted again after a restore of K09. The
	// first reason stays. Every instance adds them in the same order, so none waits for one that waits in turn.
	insertDeleted = `INSERT INTO deleted (object, reason, learnt)
SELECT DISTINCT ON (given.object) given.object, given.reason, $3::timestamptz
FROM unnest($1::text[]::uuid[], $2::text[]) AS given (object, reason) ORDER BY given.object
ON CONFLICT (object) DO UPDATE SET learnt = excluded.learnt`

	selectCiting = `SELECT conversation::text, answer::text,
  ARRAY(SELECT object::text FROM deleted WHERE object = ANY (turn.originals) ORDER BY deleted.object),
  ARRAY(SELECT reason FROM deleted WHERE object = ANY (turn.originals) ORDER BY deleted.object)
FROM turn WHERE originals && ARRAY(SELECT object FROM deleted) AND answer > $1 ORDER BY answer LIMIT $2`
	selectSealed = `SELECT key, wrapped, content FROM turn JOIN conversation ON conversation.id = turn.conversation
WHERE answer = $1`
	// changeTurn changes nothing when another instance was faster. What is not cited any more is not held back
	// either.
	changeTurn = `UPDATE turn SET content = $3, originals = coalesce($4::text[], '{}')::uuid[],
  withheld = ARRAY(SELECT source FROM unnest(withheld) AS source
    WHERE source = ANY (coalesce($4::text[], '{}')::uuid[]))
WHERE answer = $1 AND content = $2`
)

// Reached implements deletions.Store.
func (s *Store) Reached(ctx context.Context) (reached int64, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, selectReached).Scan(&reached) })
	return reached, err
}

// Learn implements deletions.Store.
func (s *Store) Learn(ctx context.Context, gone []deletions.Loss, reached int64) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		sources, reasons := split(gone)
		if _, err := tx.Exec(ctx, insertDeleted, sources, reasons, s.Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, updateReached, reached)
		return err
	})
}

// Note implements deletions.Citations. How far the deletion log is read stays as it is.
func (s *Store) Note(ctx context.Context, gone ...deletions.Loss) error {
	sources, reasons := split(gone)
	_, err := s.change(ctx, insertDeleted, sources, reasons, s.Now())
	return err
}

// split returns losses as the database takes them.
func split(gone []deletions.Loss) (sources, reasons []string) {
	for _, each := range gone {
		sources, reasons = append(sources, string(each.Source)), append(reasons, string(each.Reason))
	}
	return sources, reasons
}

// Citing implements deletions.Store.
func (s *Store) Citing(ctx context.Context, after wire.ID, most int) ([]deletions.Citing, error) {
	var found []deletions.Citing
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectCiting, cmp.Or(string(after), lowest), most)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(from pgx.CollectableRow) (deletions.Citing, error) {
			var each deletions.Citing
			var sources, reasons []string
			err := from.Scan(&each.Conversation, &each.Answer, &sources, &reasons)
			for index, source := range sources {
				loss := deletions.Loss{Source: wire.ID(source), Reason: deletions.Reason(reasons[index])}
				each.Gone = append(each.Gone, loss)
			}
			return each, err
		})
		return err
	})
	return found, err
}

// Change implements deletions.Store.
func (s *Store) Change(
	ctx context.Context, which deletions.Citing, change func(answers.Answer) (answers.Answer, error),
) error {
	found, err := s.single(ctx, which.Conversation, which.Answer)
	if err != nil || found.lock == nil {
		return err
	}
	answer, err := change(found.answer)
	if err != nil {
		return err
	}
	content, err := found.lock.sealTurn(ctx, conversations.Turn{Answer: answer})
	if err != nil {
		return err
	}
	_, err = s.change(ctx, changeTurn, string(which.Answer), found.content, content, texts(answer.Originals()))
	return err
}

// single is a kept answer as it is stored, outside of its conversation. Without a lock there is none any more.
type single struct {
	lock    *lock
	content []byte
	answer  answers.Answer
}

// single opens an answer, unless its conversation was deleted meanwhile.
func (s *Store) single(ctx context.Context, conversation, answer wire.ID) (single, error) {
	stored, sealed, gone := row{}, sealedTurn{answer: answer}, false
	stored.conversation.ID = conversation
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, selectSealed, string(answer)).Scan(&stored.key, &stored.wrapped, &sealed.content)
		if gone = errors.Is(err, pgx.ErrNoRows); gone {
			return nil
		}
		return err
	})
	if err != nil || gone {
		return single{}, err
	}
	with, err := openLock(ctx, s.keys, &stored)
	if err != nil {
		return single{}, err
	}
	turns, err := with.openWhole([]sealedTurn{sealed})
	if err != nil {
		return single{}, err
	}
	return single{with, sealed.content, turns[0].Answer}, nil
}

// Forget implements deletions.Store.
func (s *Store) Forget(ctx context.Context, before time.Time) error {
	_, err := s.change(ctx, deleteDeleted, before)
	return err
}
