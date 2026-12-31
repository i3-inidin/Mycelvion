// What a person finds in the queue, and what they do with it (K01 LLD 5.1).

package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

// The statements about the messages of one person, who is always $1.
const (
	dueOf  = "SELECT due FROM recipient WHERE person = $1 AND message = $2"
	pageOf = `SELECT message, kind, coalesce(area, ''), coalesce(workflow, ''), coalesce(about, ''), due,
  seen IS NOT NULL, coalesce(severity, ''), coalesce(outcome, ''), content_key, content_wrapped, content
FROM delivery
WHERE person = $1 AND shown AND (area IS NULL OR area = $2)
  AND ($3::timestamptz IS NULL OR (due, message) < ($3, $4))
ORDER BY due DESC, message DESC LIMIT $5`
	// deliver leaves out what was taken back since the page was read.
	deliver = `UPDATE recipient SET delivered = now()
WHERE person = $1 AND delivered IS NULL AND (message, place) IN (
  SELECT message, place FROM delivery WHERE person = $1 AND message = ANY ($2) AND state = 'queued')`
	stillShown = "SELECT message FROM delivery WHERE person = $1 AND message = ANY ($2) AND shown"
	unseenOf   = `SELECT coalesce(area, ''), count(*) FROM delivery
WHERE person = $1 AND shown AND seen IS NULL GROUP BY area ORDER BY area`
	markSeen = `UPDATE recipient SET seen = now()
WHERE person = $1 AND message = ANY ($2) AND delivered IS NOT NULL AND seen IS NULL`
)

// sealedMessage is a message for its person whose words are still sealed. A notice has none.
type sealedMessage struct {
	message.Shown

	words sealedWords
}

// sealedWords are the words of a message as they are in the database.
type sealedWords struct {
	key           *wire.KeyRef
	wrapped, data []byte
}

// open returns the words of a message. A notice has none; for every other kind the lack of them is an error.
func (w sealedWords) open(ctx context.Context, m *Messages, id wire.ID, kind message.Kind) (message.Content, error) {
	if !kind.Worded() {
		return message.Content{}, nil
	}
	if w.key == nil {
		return message.Content{}, fmt.Errorf("the message %s has lost its words", id)
	}
	return m.opened(ctx, id, keys.Sealed{Key: *w.key, Wrapped: w.wrapped, Data: w.data})
}

// List implements api.Messages. A message is delivered only after its words are there, and only what is
// delivered is in the list.
func (m *Messages) List(
	ctx context.Context, reader message.Reader, page message.Page,
) (*message.List, error) {
	found, err := m.page(ctx, reader, page)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(found))
	for index := range found {
		each := &found[index]
		says, err := each.words.open(ctx, m, each.ID, each.Kind)
		if err != nil {
			return nil, err
		}
		each.Say(says, says.For(page.Language))
		ids[index] = string(each.ID)
	}
	var made *message.List
	err = m.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, deliver, string(reader.Person), ids); err != nil {
			return err
		}
		there, err := column[wire.ID](ctx, tx, stillShown, string(reader.Person), ids)
		if err != nil {
			return err
		}
		count, err := waiting(ctx, tx, reader)
		if err != nil {
			return err
		}
		made = &message.List{Count: count}
		for _, each := range found {
			if slices.Contains(there, each.ID) {
				made.Messages = append(made.Messages, each.Shown)
			}
		}
		return nil
	})
	return made, err
}

// page reads what a person may see of the messages that follow another one, or the first ones.
func (m *Messages) page(
	ctx context.Context, reader message.Reader, page message.Page,
) (found []sealedMessage, err error) {
	err = m.store.Read(ctx, func(tx pgx.Tx) error {
		var after *time.Time
		if page.Before != "" {
			err := tx.QueryRow(ctx, dueOf, string(reader.Person), string(page.Before)).Scan(&after)
			if errors.Is(err, pgx.ErrNoRows) {
				return message.ErrUnknown
			}
			if err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, pageOf,
			string(reader.Person), string(reader.Area), after, string(page.Before), page.Limit)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (each sealedMessage, err error) {
			var due time.Time
			err = row.Scan(&each.ID, &each.Kind, &each.Area, &each.Workflow, &each.About, &due, &each.Seen,
				&each.Severity, &each.Outcome, &each.words.key, &each.words.wrapped, &each.words.data)
			each.Time = wire.At(due)
			return each, err
		})
		return err
	})
	return found, err
}

// Count implements api.Messages. Nothing counts as delivered because of it.
func (m *Messages) Count(ctx context.Context, reader message.Reader) (made message.Count, err error) {
	err = m.store.Read(ctx, func(tx pgx.Tx) error {
		made, err = waiting(ctx, tx, reader)
		return err
	})
	return made, err
}

// waiting returns how many messages the person has not seen. An area to which they do not belong any more is
// left out: they could not go there.
func waiting(ctx context.Context, tx pgx.Tx, reader message.Reader) (made message.Count, err error) {
	rows, err := tx.Query(ctx, unseenOf, string(reader.Person))
	if err != nil {
		return made, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[message.Waiting])
	for _, each := range all {
		switch {
		case each.Area == "" || each.Area == reader.Area:
			made.Unseen += each.Unseen
		case slices.Contains(reader.Areas, each.Area):
			made.Elsewhere = append(made.Elsewhere, each)
		}
	}
	return made, err
}

// See implements api.Messages.
func (m *Messages) See(ctx context.Context, person wire.Pseudonym, seen []wire.ID) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, markSeen, string(person), seen)
		return err
	})
}

// column returns the only column of what a query finds.
func column[T any](ctx context.Context, tx pgx.Tx, query string, arguments ...any) ([]T, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[T])
}
