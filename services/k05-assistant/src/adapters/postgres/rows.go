// Rows of conversations and their turns.

package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

const (
	fields = `id::text, person, area, channel, language, data_classes, key, wrapped, title, questions, created,
  active, closed`
	// own finds an open conversation of a person in an area.
	own = " WHERE id = $1 AND person = $2 AND area = $3 AND closed IS NULL"

	selectOwn  = "SELECT " + fields + " FROM conversation" + own
	selectPage = "SELECT " + fields + ` FROM conversation
WHERE person = $1 AND area = $2 AND closed IS NULL AND id < $3 ORDER BY id DESC LIMIT $4`
	takeQuestion = "UPDATE conversation SET questions = questions + 1, active = greatest(active, $4)" + own +
		" AND questions < $5 RETURNING " + fields
	insertConversation = `INSERT INTO conversation (id, person, area, channel, language, data_classes, key, wrapped,
  title, questions, created, active)
VALUES ($1, $2, $3, $4, $5, coalesce($6::text[], '{}'), $7, $8, coalesce($9::bytea, ''), $10, $11, $12)`

	selectLastTurns = `SELECT run::text, answer::text, data_class, preferences::text[],
  withheld::text[], content FROM turn
WHERE conversation = $1 ORDER BY number DESC LIMIT $2`
	insertTurn = `INSERT INTO turn (conversation, number, answer, run, data_class, content, originals, preferences)
VALUES ($1, $2, $3, $4, $5, $6, coalesce($7::text[], '{}')::uuid[], coalesce($8::text[], '{}')::uuid[])`
	// growConversation adds what a turn says about its conversation. The first one gives the title.
	growConversation = `UPDATE conversation SET title = CASE WHEN title = '' THEN $2 ELSE title END,
  data_classes = CASE WHEN $3 = ANY (data_classes) THEN data_classes ELSE array_append(data_classes, $3) END
WHERE id = $1 AND closed IS NULL`
)

// row is a conversation as the database has it: with its wrapped key, and with a sealed title.
type row struct {
	conversation conversations.Conversation
	key          wire.KeyRef
	wrapped      []byte
	title        []byte
}

// readRow reads the columns of fields.
func readRow(from pgx.CollectableRow) (row, error) {
	var found row
	var closed *time.Time
	into := &found.conversation
	err := from.Scan(&into.ID, &into.Owner.Person, &into.Owner.Area, &into.Channel, &into.Language, &into.Classes,
		&found.key, &found.wrapped, &found.title, &into.Questions, &into.Created, &into.Active, &closed)
	if closed != nil {
		into.Closed = *closed
	}
	return found, err
}

// collect returns the conversations that a statement finds.
func collect(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) ([]row, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, readRow)
}

// one returns the only conversation that a statement finds, or ErrUnknown.
func one(ctx context.Context, tx pgx.Tx, statement string, arguments ...any) (row, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return row{}, err
	}
	found, err := pgx.CollectExactlyOneRow(rows, readRow)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, conversations.ErrUnknown
	}
	return found, err
}

// insert writes a new conversation. Its title is sealed, or empty as long as there is no question.
func insert(ctx context.Context, tx pgx.Tx, made conversations.Conversation, with *lock, title []byte) error {
	_, err := tx.Exec(ctx, insertConversation, string(made.ID), string(made.Owner.Person), string(made.Owner.Area),
		made.Channel, made.Language, made.Classes, string(with.reference), with.wrapped, title, made.Questions,
		made.Created, made.Active)
	return err
}

// sealedTurn is a turn as the database has it.
type sealedTurn struct {
	run, answer wire.ID
	class       string
	preferences []string
	// withheld are the originals and statements that K09 does not know.
	withheld []string
	content  []byte
}

// lastTurns returns the last turns of a conversation, the oldest of them first.
func lastTurns(ctx context.Context, tx pgx.Tx, conversation wire.ID, most int) ([]sealedTurn, error) {
	rows, err := tx.Query(ctx, selectLastTurns, string(conversation), most)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, func(from pgx.CollectableRow) (sealedTurn, error) {
		var each sealedTurn
		err := from.Scan(&each.run, &each.answer, &each.class, &each.preferences, &each.withheld, &each.content)
		return each, err
	})
	slices.Reverse(found)
	return found, err
}

// texts returns identifiers as the database takes them.
func texts(ids []wire.ID) []string {
	var found []string
	for _, each := range ids {
		found = append(found, string(each))
	}
	return found
}

// identifiers is the opposite of texts.
func identifiers(texts []string) []wire.ID {
	var found []wire.ID
	for _, each := range texts {
		found = append(found, wire.ID(each))
	}
	return found
}
