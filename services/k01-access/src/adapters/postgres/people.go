// What K01 keeps about people (K01 LLD 5.2): their sessions, and what they were told.

package postgres

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// atOnce bounds a page of what K01 has about a person.
const atOnce = 200

// The statements about people; $1 is always the person.
const (
	namesPerson = `SELECT EXISTS (SELECT FROM session WHERE person = $1)
  OR EXISTS (SELECT FROM recipient WHERE person = $1)`
	sessionsOf = `SELECT id, signed_in, area, areas, connection, used, ends FROM session
WHERE person = $1 AND id > $2 ORDER BY id LIMIT $3`
	messagesOf = `SELECT message, due, coalesce(area, ''), until, kind, coalesce(workflow, ''),
  coalesce(about, ''), delivered, seen, coalesce(severity, ''), coalesce(outcome, ''),
  content_key, content_wrapped, content
FROM delivery WHERE person = $1 AND message > $2 ORDER BY message LIMIT $3`
	endSessionsOf = "DELETE FROM session WHERE person = $1 RETURNING id, run, ends"
	// lockMessagesOf lets two people of one message go one after the other, so that the last one is
	// recognised as the last.
	lockMessagesOf = `SELECT id FROM message
WHERE id IN (SELECT message FROM recipient WHERE person = $1) ORDER BY id FOR UPDATE`
	// takeOut leaves everybody a number: what still waited for the person is undeliverable now.
	takeOut = `UPDATE recipient SET person = NULL, seen = NULL, undeliverable = undeliverable
  OR (message, place) IN (SELECT message, place FROM delivery WHERE person = $1 AND state = 'queued')
WHERE person = $1`
)

// People implements datarequests.Kept.
type People struct {
	sessions *Sessions
	messages *Messages
}

// NewPeople returns what the unit keeps about people. A session that goes with its person ends as every
// other one does.
func NewPeople(sessions *Sessions, messages *Messages) *People {
	return &People{sessions: sessions, messages: messages}
}

// Named implements datarequests.Kept.
func (*People) Named(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (named bool, err error) {
	err = tx.QueryRow(ctx, namesPerson, string(person)).Scan(&named)
	return named, err
}

// record is a record of which the words may still be sealed.
type record struct {
	personal.Record

	words sealedWords
}

// Export implements datarequests.Kept. K18 has to open the words of messages, which is no work for a
// transaction.
func (p *People) Export(
	ctx context.Context, after wire.ID, whose func(ctx context.Context, tx pgx.Tx) (wire.Pseudonym, error),
) (made personal.Page, err error) {
	var found []record
	err = p.sessions.store.Read(ctx, func(tx pgx.Tx) error {
		person, err := whose(ctx, tx)
		if err != nil {
			return err
		}
		sessions, err := recordsOf(ctx, tx, sessionRecord, sessionsOf, string(person), string(after), atOnce+1)
		if err != nil {
			return err
		}
		messages, err := recordsOf(ctx, tx, messageRecord, messagesOf, string(person), string(after), atOnce+1)
		found = append(sessions, messages...)
		return err
	})
	if err != nil {
		return made, err
	}
	slices.SortFunc(found, func(a, b record) int { return cmp.Compare(a.ID, b.ID) })
	if len(found) > atOnce {
		found, made.Next = found[:atOnce], found[atOnce-1].ID
	}
	for _, each := range found {
		if each.Content, err = each.words.open(ctx, p.messages, each.ID, each.Kind); err != nil {
			return made, err
		}
		made.Records = append(made.Records, each.Record)
	}
	return made, nil
}

// recordsOf returns what a query finds.
func recordsOf(
	ctx context.Context, tx pgx.Tx, read pgx.RowToFunc[record], query string, arguments ...any,
) ([]record, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, read)
}

// sessionRecord reads what the person may know about a session. Neither the hash of the cookie nor the
// id_token is among it.
func sessionRecord(row pgx.CollectableRow) (record, error) {
	found := record{Record: personal.Record{What: personal.Session}}
	var signedIn, used, ends time.Time
	err := row.Scan(&found.ID, &signedIn, &found.Area, &found.Areas, &found.Connection, &used, &ends)
	found.Time, found.Used, found.Until = wire.At(signedIn), wire.At(used), wire.At(ends)
	return found, err
}

// messageRecord reads a message.
func messageRecord(row pgx.CollectableRow) (record, error) {
	found := record{Record: personal.Record{What: personal.Message}}
	var due, until time.Time
	var delivered, seen *time.Time
	err := row.Scan(&found.ID, &due, &found.Area, &until, &found.Kind, &found.Workflow, &found.About,
		&delivered, &seen, &found.Severity, &found.Outcome,
		&found.words.key, &found.words.wrapped, &found.words.data)
	found.Time, found.Until = wire.At(due), wire.At(until)
	if delivered != nil {
		found.Delivered = wire.At(*delivered)
	}
	if seen != nil {
		found.Seen = wire.At(*seen)
	}
	return found, err
}

// Erase implements datarequests.Kept. The words of a message can name the person, so they go with the last
// one who could read them.
func (p *People) Erase(ctx context.Context, tx pgx.Tx, person wire.Pseudonym) (bool, error) {
	ended, err := p.sessions.endIn(ctx, tx, session.Ended, endSessionsOf, string(person))
	if err != nil {
		return false, err
	}
	told, err := column[string](ctx, tx, lockMessagesOf, string(person))
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, takeOut, string(person)); err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, forgetWords, told, false)
	return ended > 0 || len(told) > 0, err
}
