// Sessions of the web application.

package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// The statements about sessions.
const (
	addSession = `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	useSession = `UPDATE session SET used = now()
WHERE value_hash = $1 AND ends > now() AND used > now() - make_interval(secs => $2)
RETURNING id, person, areas, area, signed_in, used, ends, run`
	identityOfSession = "SELECT id, identity_key, identity_wrapped, identity FROM session WHERE value_hash = $1"
	moveSession       = "UPDATE session SET area = $2 WHERE value_hash = $1"
	removeSession     = "DELETE FROM session WHERE value_hash = $1"
)

// Sessions implements session.Store.
type Sessions struct {
	store *store.Store
	box   *keys.Box
}

// NewSessions returns the sessions in a database. The box seals what K02 has given for them.
func NewSessions(database *store.Store, box *keys.Box) *Sessions {
	return &Sessions{store: database, box: box}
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
			string(sealed.Key), sealed.Wrapped, sealed.Data, string(begun.Run), begun.Ends)
		return err
	})
}

// Use implements session.Store.
func (s *Sessions) Use(ctx context.Context, value string) (*session.Session, error) {
	var found session.Session
	err := s.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, useSession, hashed(value), session.IdleLife.Seconds()).Scan(
			&found.ID, &found.Person, &found.Areas, &found.Area, &found.SignedIn,
			&found.Used, &found.Ends, &found.Run)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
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
	return string(identity), err
}

// Move implements session.Store.
func (s *Sessions) Move(ctx context.Context, value string, area wire.Area) error {
	return s.change(ctx, moveSession, hashed(value), string(area))
}

// Remove implements session.Store.
func (s *Sessions) Remove(ctx context.Context, value string) error {
	return s.change(ctx, removeSession, hashed(value))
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
