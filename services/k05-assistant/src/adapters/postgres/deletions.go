// What nobody can cite any more, and the kept answers that do (K05 LLD 3.4).

package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"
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
	selectCited = `SELECT answer::text, originals::text[] FROM turn
WHERE answer > $1 AND originals <> '{}' ORDER BY answer LIMIT $2`
	selectSealed = `SELECT key, wrapped, content FROM turn JOIN conversation ON conversation.id = turn.conversation
WHERE answer = $1`
	// changeTurn changes nothing when another instance was faster.
	changeTurn = `UPDATE turn SET content = $3, originals = coalesce($4::text[], '{}')::uuid[]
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

// Cited implements deletions.Citations.
func (s *Store) Cited(ctx context.Context, after wire.ID, most int) (cited []wire.ID, last wire.ID, err error) {
	err = s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectCited, cmp.Or(string(after), lowest), most)
		if err != nil {
			return err
		}
		var originals []string
		_, err = pgx.ForEachRow(rows, []any{&last, &originals}, func() error {
			cited = append(cited, identifiers(originals)...)
			return nil
		})
		return err
	})
	slices.Sort(cited)
	return slices.Compact(cited), last, err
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
	stored, sealed, gone := row{}, sealedTurn{answer: which.Answer}, false
	stored.conversation.ID = which.Conversation
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, selectSealed, string(which.Answer)).
			Scan(&stored.key, &stored.wrapped, &sealed.content)
		if gone = errors.Is(err, pgx.ErrNoRows); gone {
			return nil // The conversation was deleted meanwhile.
		}
		return err
	})
	if err != nil || gone {
		return err
	}
	with, err := openLock(ctx, s.keys, &stored)
	if err != nil {
		return err
	}
	turns, err := with.openTurns([]sealedTurn{sealed})
	if err != nil {
		return err
	}
	answer, err := change(turns[0].Answer)
	if err != nil {
		return err
	}
	content, err := with.sealTurn(ctx, conversations.Turn{Answer: answer})
	if err != nil {
		return err
	}
	_, err = s.change(ctx, changeTurn, string(which.Answer), sealed.content, content, texts(answer.Originals()))
	return err
}

// Forget implements deletions.Store.
func (s *Store) Forget(ctx context.Context, before time.Time) error {
	_, err := s.change(ctx, deleteDeleted, before)
	return err
}
