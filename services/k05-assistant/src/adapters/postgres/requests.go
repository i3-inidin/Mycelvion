// What a person can ask for all their conversations: to get them, and to have them deleted (K05 LLD 3.3). Both
// are for all areas, and for conversations that have ended as well.

package postgres

import (
	"cmp"
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/endings"
)

const (
	hasAny     = "SELECT EXISTS (SELECT FROM conversation WHERE person = $1)"
	selectNext = "SELECT " + fields + " FROM conversation WHERE person = $1 AND id > $2 ORDER BY id LIMIT 2"
	erase      = `DELETE FROM conversation WHERE id IN (
  SELECT id FROM conversation WHERE person = $1 ORDER BY id LIMIT $2) RETURNING ` + endingFields
)

// Has reports whether there is a conversation of a person.
func (s *Store) Has(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (has bool, err error) {
	err = tx.QueryRow(ctx, hasAny, string(person)).Scan(&has)
	return has, err
}

// Next returns the oldest conversation of a person after the given one, with everything that is stored in it.
// The transaction that reads it also says who the person is.
func (s *Store) Next(
	ctx context.Context, after wire.ID, whose func(ctx context.Context, tx pgx.Tx) (wire.Pseudonym, error),
) (conversations.Export, error) {
	var found []row
	var sealed []sealedTurn
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		person, err := whose(ctx, tx)
		if err != nil {
			return err
		}
		found, err = collect(ctx, tx, selectNext, string(person), cmp.Or(string(after), lowest))
		if err != nil || len(found) == 0 {
			return err
		}
		sealed, err = lastTurns(ctx, tx, found[0].conversation.ID, found[0].conversation.Questions)
		return err
	})
	if err != nil || len(found) == 0 {
		return conversations.Export{}, err
	}
	turns, err := s.content(ctx, &found[0], sealed, (*lock).openStored)
	if err != nil {
		return conversations.Export{}, err
	}
	return conversations.Export{Conversation: found[0].conversation, Turns: turns, More: len(found) > 1}, nil
}

// Erase deletes conversations of a person with their keys and returns them, the oldest ones first and at most
// so many. They are gone when the transaction is.
func (s *Store) Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym, most int) ([]endings.Ending, error) {
	rows, err := tx.Query(ctx, erase, string(person), most)
	if err != nil {
		return nil, err
	}
	gone, err := pgx.CollectRows(rows, readEnding)
	if err != nil || len(gone) == 0 {
		return nil, err
	}
	_, err = tx.Exec(ctx, updateKnown, s.Now())
	return gone, err
}
