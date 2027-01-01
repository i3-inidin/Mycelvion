// Sessions of people at the units of K01 (K02 LLD part 4, 4).

package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// The statements about sessions. Every new session takes some out that have ended by themselves.
const (
	startSession = `INSERT INTO session (id, person, client, scope, signed_in, code_hash, ends,
  assertion_hash, class, methods)
VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(secs => $7), nullif($8::text, ''), $9, $10) RETURNING ends`
	useSession = `UPDATE session SET used = now()
WHERE id = $1 AND ends > now() AND used > now() - make_interval(secs => $2)
RETURNING id, person, client, scope, signed_in, ends`
	endSession = `WITH ended AS (DELETE FROM session WHERE id = $1 AND client = $2)
SELECT EXISTS (SELECT FROM session WHERE id = $1 AND client <> $2)`
	endSessionOf = "DELETE FROM session WHERE code_hash = $1"
	dropSessions = `DELETE FROM session WHERE id IN (
  SELECT id FROM session WHERE ends <= now() LIMIT 100 FOR UPDATE SKIP LOCKED)`
)

// Sessions implements signin.Store.
type Sessions struct{ store *store.Store }

// NewSessions returns the sessions in a database.
func NewSessions(database *store.Store) *Sessions {
	return &Sessions{store: database}
}

// Start implements signin.Store.
func (s *Sessions) Start(
	ctx context.Context, begun tokens.Opened, code string, life time.Duration,
) (ends time.Time, err error) {
	err = s.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, dropSessions); err != nil {
			return err
		}
		return tx.QueryRow(ctx, startSession, string(begun.ID), string(begun.Person), string(begun.Client),
			[]string(begun.Scope), begun.SignedIn, hashed(code), life.Seconds(),
			string(begun.Assertion), begun.Class, list(begun.Methods)).Scan(&ends)
	})
	return ends, err
}

// Use implements signin.Store.
func (s *Sessions) Use(ctx context.Context, id wire.ID, idle time.Duration) (*tokens.Session, error) {
	var found tokens.Session
	var scope []string
	err := s.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, useSession, string(id), idle.Seconds()).Scan(
			&found.ID, &found.Person, &found.Client, &scope, &found.SignedIn, &found.Ends)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	found.Scope = tokens.NewScope(scope...)
	return &found, nil
}

// End implements signin.Store.
func (s *Sessions) End(ctx context.Context, id wire.ID, client wire.Pseudonym) (elsewhere bool, err error) {
	err = s.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, endSession, string(id), string(client)).Scan(&elsewhere)
	})
	return elsewhere, err
}

// EndOf implements signin.Store.
func (s *Sessions) EndOf(ctx context.Context, code string) (ended bool, err error) {
	err = s.store.Write(ctx, func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, endSessionOf, hashed(code))
		ended = result.RowsAffected() > 0
		return err
	})
	return ended, err
}
