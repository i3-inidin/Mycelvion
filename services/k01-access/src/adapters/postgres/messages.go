// The queue of what people are to be told (K01 LLD 5.1): how messages come in, and where they are.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

// The statements about whole messages.
const (
	lockRun = "SELECT pg_advisory_xact_lock(hashtextextended('messages of ' || $1::text, 0))"
	// startOf is when a message can begin: at once, or after those of its run when it has a rate.
	startOf    = "SELECT greatest(now(), max(run_goes_on)) FROM message WHERE run = $1 AND $2"
	addMessage = `INSERT INTO message (id, sender, kind, area, workflow, run, about, fingerprint,
  content_key, content_wrapped, content, run_goes_on, until, severity, outcome, untold)
VALUES ($1, $2, $3, nullif($4, ''), nullif($5, ''), nullif($6, ''), nullif($7, ''), nullif($8, ''),
  nullif($9, ''), $10, $11, $12, $13, nullif($14, ''), nullif($15, ''), $16)
ON CONFLICT (id) DO NOTHING`
	// addRecipients keeps no name of somebody who has left: nothing reaches them any more.
	addRecipients = `INSERT INTO recipient (message, place, person, due, undeliverable)
SELECT $1, place, CASE WHEN NOT gone THEN person END, due, gone
FROM (
  SELECT person, due, place, EXISTS (SELECT FROM leaver WHERE leaver.person = given.person) AS gone
  FROM unnest($2::text[], $3::timestamptz[]) WITH ORDINALITY AS given (person, due, place)
) AS checked`
	// forgetWords takes what only people need from messages that nobody can have any more. What stays is
	// for the numbers, and for the rate of the run. An incident is not about its people.
	forgetWords = `UPDATE message SET content_key = NULL, content_wrapped = NULL, content = NULL, workflow = NULL,
  outcome = NULL, about = CASE WHEN kind = 'incident' THEN about END,
  fingerprint = CASE WHEN $2 THEN fingerprint END
WHERE id = ANY ($1) AND NOT EXISTS (
  SELECT FROM recipient WHERE recipient.message = message.id AND person IS NOT NULL)`
	// isSame says no when K01 cannot know it any more.
	isSame  = "SELECT sender = $2 AND coalesce(fingerprint = $3, false) FROM message WHERE id = $1"
	stateOf = `SELECT count(*) FILTER (WHERE state = 'queued'), count(*) FILTER (WHERE state = 'delivered'),
  count(*) FILTER (WHERE state = 'undeliverable'), count(*) FILTER (WHERE state = 'expired'),
  count(*) FILTER (WHERE state = 'withdrawn')
FROM delivery WHERE message = $1 AND sender = $2 AND NOT outdated`
	withdraw = "UPDATE message SET withdrawn = now() WHERE id = $1 AND withdrawn IS NULL"
)

// Messages implements api.Messages.
type Messages struct {
	store     *store.Store
	box       *keys.Box
	catalogue *problem.Catalogue
}

// NewMessages returns the queue in a database. The box seals what the messages say.
func NewMessages(database *store.Store, box *keys.Box, catalogue *problem.Catalogue) *Messages {
	return &Messages{store: database, box: box, catalogue: catalogue}
}

// Send implements api.Messages. Everything that belongs to the message is one transaction.
func (m *Messages) Send(
	ctx context.Context, request *server.Request, given *message.Message,
	reply func(state message.State) *server.Answer,
) (answer *server.Answer, err error) {
	content, err := json.Marshal(given.Content, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("content of the message %s: %w", given.ID, err)
	}
	sealed, err := m.box.Seal(ctx, content, wordsOf(given.ID))
	if err != nil {
		return nil, err
	}
	err = m.store.Write(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, m.catalogue, request, func() (*server.Answer, error) {
			if err := add(ctx, tx, given, sealed); err != nil {
				return nil, err
			}
			state, err := stateIn(ctx, tx, given.Sender, given.ID)
			return reply(state), err
		})
		return err
	})
	return answer, err
}

// add puts a message into the queue, unless it is there already.
func add(ctx context.Context, tx pgx.Tx, given *message.Message, sealed keys.Sealed) error {
	added, err := insert(ctx, tx, given, sealed)
	if err != nil || added {
		return err
	}
	same := false
	err = tx.QueryRow(ctx, isSame, string(given.ID), given.Sender, string(given.Fingerprint)).Scan(&same)
	if err == nil && !same {
		err = message.ErrOther
	}
	return err
}

// insert puts a message with a new ID into the queue, and reports whether the ID was new.
func insert(ctx context.Context, tx pgx.Tx, given *message.Message, sealed keys.Sealed) (bool, error) {
	if given.Rate > 0 {
		if _, err := tx.Exec(ctx, lockRun, string(given.Run)); err != nil {
			return false, err
		}
	}
	var start time.Time
	if err := tx.QueryRow(ctx, startOf, string(given.Run), given.Rate > 0).Scan(&start); err != nil {
		return false, err
	}
	times, next := given.Times(start)
	added, err := tx.Exec(ctx, addMessage, string(given.ID), given.Sender, string(given.Kind),
		string(given.Area), given.Workflow, string(given.Run), string(given.About), string(given.Fingerprint),
		string(sealed.Key), sealed.Wrapped, sealed.Data, next, given.Until.Time,
		given.Severity, string(given.Outcome), given.Untold)
	if err != nil || added.RowsAffected() == 0 {
		return false, err
	}
	if _, err = tx.Exec(ctx, addRecipients, string(given.ID), given.Recipients, times); err != nil {
		return false, err
	}
	// The sender may send it again, so K01 has to recognise it also when all its people have left.
	_, err = tx.Exec(ctx, forgetWords, []string{string(given.ID)}, true)
	return true, err
}

// State implements api.Messages.
func (m *Messages) State(ctx context.Context, sender string, id wire.ID) (found message.State, err error) {
	err = m.store.Read(ctx, func(tx pgx.Tx) error {
		found, err = stateIn(ctx, tx, sender, id)
		return err
	})
	return found, err
}

// stateIn returns where a message of a sender is, or message.ErrUnknown.
func stateIn(ctx context.Context, tx pgx.Tx, sender string, id wire.ID) (message.State, error) {
	found := message.State{ID: id}
	err := tx.QueryRow(ctx, stateOf, string(id), sender).Scan(
		&found.Queued, &found.Delivered, &found.Undeliverable, &found.Expired, &found.Withdrawn)
	if err == nil && found.Recipients() == 0 {
		err = message.ErrUnknown
	}
	return found, err
}

// Withdraw implements api.Messages.
func (m *Messages) Withdraw(ctx context.Context, sender string, id wire.ID) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := stateIn(ctx, tx, sender, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, withdraw, string(id))
		return err
	})
}

// wordsOf names the place of what a message says, so that nobody can put it into another message.
func wordsOf(id wire.ID) string {
	return "message/" + string(id)
}

// opened returns what a message says.
func (m *Messages) opened(ctx context.Context, id wire.ID, sealed keys.Sealed) (says message.Content, err error) {
	content, err := m.box.Open(ctx, sealed, wordsOf(id))
	if err != nil {
		return says, err
	}
	if err := json.Unmarshal(content, &says); err != nil {
		return says, fmt.Errorf("content of the message %s: %w", id, err)
	}
	return says, nil
}
