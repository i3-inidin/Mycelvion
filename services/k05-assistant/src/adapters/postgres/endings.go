// The end of conversations: closed for the person, and later deleted with their keys (K05 LLD 3.2).

package postgres

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	endingFields = "id::text, person, reason, questions, recorded"

	closeOwn      = "UPDATE conversation SET closed = $4, reason = 'person'" + own + " RETURNING " + endingFields
	closeInactive = `UPDATE conversation SET closed = $1, reason = 'retention' WHERE id IN (
  SELECT id FROM conversation WHERE closed IS NULL AND active < $2 ORDER BY active LIMIT $3 FOR UPDATE SKIP LOCKED)`
	selectEnded = "SELECT " + endingFields + ` FROM conversation
WHERE closed IS NOT NULL AND id > $1 ORDER BY id LIMIT $2`
	recordEnding = "UPDATE conversation SET recorded = true WHERE id = $1"
	repeatEnding = `UPDATE conversation SET closed = $2, reason = $3, recorded = true
WHERE id = $1 AND closed IS NULL`
	deleteConversation = "DELETE FROM conversation WHERE id = $1"
	selectKnown        = "SELECT known FROM replay"
	updateKnown        = "UPDATE replay SET known = greatest(known, $1)"
)

// readEnding reads the columns of endingFields.
func readEnding(from pgx.CollectableRow) (endings.Ending, error) {
	var found endings.Ending
	err := from.Scan(&found.Conversation, &found.Person, &found.Reason, &found.Questions, &found.Recorded)
	return found, err
}

// Close ends a conversation at the wish of its owner. From here on it does not exist for anybody.
func (s *Store) Close(ctx context.Context, owner conversations.Owner, id wire.ID) (endings.Ending, error) {
	var ending endings.Ending
	err := s.database.Write(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, closeOwn, string(id), string(owner.Person), string(owner.Area), s.Now())
		if err != nil {
			return err
		}
		ending, err = pgx.CollectExactlyOneRow(rows, readEnding)
		if errors.Is(err, pgx.ErrNoRows) {
			return conversations.ErrUnknown
		}
		return err
	})
	return ending, err
}

// CloseInactive implements endings.Store.
func (s *Store) CloseInactive(ctx context.Context, since time.Time, most int) (int, error) {
	closed, err := s.change(ctx, closeInactive, s.Now(), since, most)
	return int(closed), err
}

// Ended implements endings.Store.
func (s *Store) Ended(ctx context.Context, after wire.ID, most int) ([]endings.Ending, error) {
	var found []endings.Ending
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectEnded, cmp.Or(string(after), lowest), most)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, readEnding)
		return err
	})
	return found, err
}

// Record implements endings.Store.
func (s *Store) Record(ctx context.Context, conversation wire.ID) error {
	return s.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, recordEnding, string(conversation)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, updateKnown, s.Now())
		return err
	})
}

// Destroy implements endings.Store.
func (s *Store) Destroy(ctx context.Context, conversation wire.ID) (bool, error) {
	found := false
	err := s.database.Write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, deleteConversation, string(conversation))
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		found = true
		_, err = tx.Exec(ctx, updateKnown, s.Now())
		return err
	})
	return found && err == nil, err
}

// Repeat implements endings.Store.
func (s *Store) Repeat(ctx context.Context, ending endings.Ending, destroyed bool) (bool, error) {
	if destroyed {
		changed, err := s.change(ctx, deleteConversation, string(ending.Conversation))
		return changed > 0, err
	}
	changed, err := s.change(ctx, repeatEnding, string(ending.Conversation), s.Now(), string(ending.Reason))
	return changed > 0, err
}

// Known implements endings.Store.
func (s *Store) Known(ctx context.Context) (time.Time, error) {
	var known time.Time
	err := s.database.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, selectKnown).Scan(&known) })
	return known, err
}

// KnowUntil implements endings.Store.
func (s *Store) KnowUntil(ctx context.Context, until time.Time) error {
	_, err := s.change(ctx, updateKnown, until)
	return err
}

// change runs one statement and returns how many rows it has changed.
func (s *Store) change(ctx context.Context, statement string, arguments ...any) (int64, error) {
	var changed int64
	err := s.database.Write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, statement, arguments...)
		changed = result.RowsAffected()
		return err
	})
	return changed, err
}
