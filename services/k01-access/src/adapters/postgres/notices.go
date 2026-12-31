// The part of the queue that no component calls (K01 LLD 5.1): messages that follow from events, and people
// who leave.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

const (
	// endNotices takes back what people were told about an incident, except for one message.
	endNotices = `UPDATE message SET withdrawn = now()
WHERE kind = 'incident' AND about = $1 AND withdrawn IS NULL AND id <> $2`
	countUntold = `SELECT count(DISTINCT about) FROM message
WHERE kind = 'incident' AND untold AND withdrawn IS NULL AND until > now()`
	leave       = "INSERT INTO leaver (person, since) VALUES ($1, now()) ON CONFLICT (person) DO NOTHING"
	missMessage = `UPDATE recipient SET undeliverable = true
WHERE (message, place) IN (SELECT message, place FROM delivery WHERE person = $1 AND state = 'queued')`
	comeBack = "DELETE FROM leaver WHERE person = $1"
)

// Notify implements notices.Queue.
func (m *Messages) Notify(ctx context.Context, given *message.Message) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error { return m.NotifyIn(ctx, tx, given) })
}

// NotifyIn implements notices.Queue. Only a message that is new takes the place of others: when an old
// event comes again, a later one may have been here already.
func (*Messages) NotifyIn(ctx context.Context, tx pgx.Tx, given *message.Message) error {
	added, err := insert(ctx, tx, given, keys.Sealed{})
	if err != nil || !added || given.Kind != message.Incident {
		return err
	}
	_, err = tx.Exec(ctx, endNotices, string(given.About), string(given.ID))
	return err
}

// Over implements notices.Queue.
func (m *Messages) Over(ctx context.Context, incident wire.ID) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, endNotices, string(incident), "")
		return err
	})
}

// Untold implements notices.Queue.
func (m *Messages) Untold(ctx context.Context) (count int, err error) {
	err = m.store.Read(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, countUntold).Scan(&count) })
	return count, err
}

// Leave implements notices.Queue.
func (m *Messages) Leave(ctx context.Context, person wire.Pseudonym) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, leave, string(person)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, missMessage, string(person))
		return err
	})
}

// Return implements notices.Queue.
func (m *Messages) Return(ctx context.Context, person wire.Pseudonym) error {
	return m.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, comeBack, string(person))
		return err
	})
}
