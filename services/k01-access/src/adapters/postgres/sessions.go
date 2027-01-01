// Sessions of the web application.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// The statements about sessions.
const (
	addSession = `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends, used, idle_seconds, connection)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now() - make_interval(secs => $12), $13, $14)`
	// goesOn is for a session whose time is not over. Everything about that goes by the clock of the database.
	goesOn      = "ends > now() AND used > now() - make_interval(secs => idle_seconds)"
	findSession = `SELECT id, person, areas, area, signed_in, used, ends, run, idle_seconds, connection, now()
FROM session WHERE value_hash = $1 AND ` + goesOn
	// renewSession takes both values from the newest token: answers of K02 can overtake each other.
	renewSession = `UPDATE session SET used = greatest(used, now() - make_interval(secs => $2)),
  idle_seconds = CASE WHEN used <= now() - make_interval(secs => $2) THEN $3 ELSE idle_seconds END
WHERE value_hash = $1`
	identityOfSession = "SELECT id, identity_key, identity_wrapped, identity FROM session WHERE value_hash = $1"
	moveSession       = "UPDATE session SET area = $2 WHERE value_hash = $1"
	removeSession     = "DELETE FROM session WHERE value_hash = $1"
	closeSession      = "DELETE FROM session WHERE value_hash = $1 RETURNING id, run, ends"
	// closeIfOver waits for a change of the session that is under way, and looks at what that has left.
	closeIfOver    = "DELETE FROM session WHERE value_hash = $1 AND NOT (" + goesOn + ") RETURNING id, run, ends"
	isThere        = "SELECT EXISTS (SELECT FROM session WHERE value_hash = $1)"
	endSession     = "DELETE FROM session WHERE id = $1 RETURNING id, run, ends"
	expireSessions = `DELETE FROM session WHERE id IN (
  SELECT id FROM session WHERE NOT (` + goesOn + `)
  LIMIT 100 FOR UPDATE SKIP LOCKED)
RETURNING id, run, ends`
)

// Announcer lets others know about the end of a session. It works in the transaction of the end, so they
// hear about every end, and about nothing else.
type Announcer interface {
	Announce(ctx context.Context, tx pgx.Tx, over *session.Session, how session.End) error
}

// Sessions implements session.Store.
type Sessions struct {
	store     *store.Store
	box       *keys.Box
	announcer Announcer
}

// NewSessions returns the sessions in a database. The box seals what K02 has given for them.
func NewSessions(database *store.Store, box *keys.Box, announcer Announcer) *Sessions {
	return &Sessions{store: database, box: box, announcer: announcer}
}

// Add implements session.Store.
func (s *Sessions) Add(ctx context.Context, value string, begun *session.Session, identity string) error {
	sealed, err := s.box.Seal(ctx, []byte(identity), sealedAt(begun.ID))
	if err != nil {
		return err
	}
	return s.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, addSession, hashed(value), string(begun.ID), string(begun.Person),
			begun.Areas, string(begun.Area), begun.SignedIn,
			string(sealed.Key), sealed.Wrapped, sealed.Data, string(begun.Run), begun.Ends,
			time.Since(begun.Used).Seconds(), int(begun.Idle.Seconds()), begun.Connection)
		return err
	})
}

// Find implements session.Store.
func (s *Sessions) Find(ctx context.Context, value string) (*session.Session, error) {
	var found session.Session
	var idle int
	err := s.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, findSession, hashed(value)).Scan(
			&found.ID, &found.Person, &found.Areas, &found.Area, &found.SignedIn,
			&found.Used, &found.Ends, &found.Run, &idle, &found.Connection, &found.Now)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	found.Idle = time.Duration(idle) * time.Second
	return &found, nil
}

// Renew implements session.Store.
func (s *Sessions) Renew(ctx context.Context, value string, asked time.Time, idle time.Duration) error {
	return s.store.Write(ctx, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, renewSession, hashed(value), time.Since(asked).Seconds(), int(idle.Seconds()))
		if err == nil && done.RowsAffected() == 0 {
			err = session.ErrOver
		}
		return err
	})
}

// Identity implements session.Store.
func (s *Sessions) Identity(ctx context.Context, value string) (string, error) {
	var id wire.ID
	var sealed keys.Sealed
	err := s.store.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, identityOfSession, hashed(value)).Scan(
			&id, &sealed.Key, &sealed.Wrapped, &sealed.Data)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", session.ErrOver
	}
	if err != nil {
		return "", err
	}
	identity, err := s.box.Open(ctx, sealed, sealedAt(id))
	if keyHalted(err) {
		return "", fmt.Errorf("%w: %w", session.ErrOver, err)
	}
	return string(identity), err
}

// keyHalted reports whether the key that seals the sessions is halted itself. K18 opens them during every other halt
// (k18.key-rules.v1). Somebody may have got hold of the key then, so what it has sealed counts no more, and the
// person signs in anew.
func keyHalted(err error) bool {
	received, answered := client.Received(err)
	return answered && received.Code == "k18.halted.halt"
}

// Move implements session.Store.
func (s *Sessions) Move(ctx context.Context, value string, area wire.Area) error {
	return s.change(ctx, moveSession, hashed(value), string(area))
}

// Remove implements session.Store.
func (s *Sessions) Remove(ctx context.Context, value string) error {
	return s.change(ctx, removeSession, hashed(value))
}

// End implements session.Store.
func (s *Sessions) End(ctx context.Context, id wire.ID, how session.End) error {
	_, err := s.end(ctx, how, endSession, string(id))
	return err
}

// Close implements session.Store.
func (s *Sessions) Close(ctx context.Context, value string) error {
	_, err := s.end(ctx, session.Expired, closeSession, hashed(value))
	return err
}

// CloseIfOver implements session.Store. For a transaction it is the same time from its begin to its end, so a
// session that is still there after the statement goes on.
func (s *Sessions) CloseIfOver(ctx context.Context, value string) (still bool, err error) {
	err = s.store.Write(ctx, func(tx pgx.Tx) error {
		ended, err := s.endIn(ctx, tx, session.Expired, closeIfOver, hashed(value))
		if err != nil || ended > 0 {
			return err
		}
		return tx.QueryRow(ctx, isThere, hashed(value)).Scan(&still)
	})
	return still, err
}

// Expire implements session.Store.
func (s *Sessions) Expire(ctx context.Context) error {
	for {
		ended, err := s.end(ctx, session.Expired, expireSessions)
		if err != nil || ended == 0 {
			return err
		}
	}
}

// end removes the sessions that a statement returns, and announces it. It returns how many they were.
func (s *Sessions) end(
	ctx context.Context, how session.End, statement string, arguments ...any,
) (ended int, err error) {
	err = s.store.Write(ctx, func(tx pgx.Tx) error {
		ended, err = s.endIn(ctx, tx, how, statement, arguments...)
		return err
	})
	return ended, err
}

// endIn does the same as part of a transaction.
func (s *Sessions) endIn(
	ctx context.Context, tx pgx.Tx, how session.End, statement string, arguments ...any,
) (int, error) {
	rows, err := tx.Query(ctx, statement, arguments...)
	if err != nil {
		return 0, err
	}
	all, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*session.Session, error) {
		var over session.Session
		return &over, row.Scan(&over.ID, &over.Run, &over.Ends)
	})
	if err != nil {
		return 0, err
	}
	for _, over := range all {
		if err := s.announcer.Announce(ctx, tx, over, how); err != nil {
			return 0, err
		}
	}
	return len(all), nil
}

// change carries out a statement of which nobody needs the result.
func (s *Sessions) change(ctx context.Context, statement string, arguments ...any) error {
	return s.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, statement, arguments...)
		return err
	})
}

// sealedAt binds a sealed id_token to its session.
func sealedAt(id wire.ID) string {
	return "session/" + string(id)
}
