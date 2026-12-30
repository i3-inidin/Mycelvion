// Sessions of the web application.

package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// The statements about sessions.
const (
	addSession = `INSERT INTO session (value_hash, id, person, areas, area, signed_in,
  identity_key, identity_wrapped, identity, run, ends)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`
	removeSession = "DELETE FROM session WHERE value_hash = $1"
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
func (s *Sessions) Add(ctx context.Context, value string, begun *session.Session) error {
	sealed, err := s.box.Seal(ctx, []byte(begun.Identity), "session/"+string(begun.ID))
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

// Remove implements session.Store.
func (s *Sessions) Remove(ctx context.Context, value string) error {
	return s.store.Write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, removeSession, hashed(value))
		return err
	})
}
