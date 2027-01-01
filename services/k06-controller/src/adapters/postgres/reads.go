// What is read of sessions without changing them.

package postgres

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	selectSession = "SELECT content, revision FROM session "
	sessionByID   = selectSession + "WHERE id = $1"
	sessionByKey  = selectSession + "WHERE thumbprint = $1"

	definitionOf = "SELECT content FROM definition WHERE hash = $1"
	stepsAfter   = "SELECT content FROM step WHERE session = $1 AND revision > $2 ORDER BY number"
	newsAfter    = "SELECT content FROM news WHERE session = $1 AND number > $2 ORDER BY number"
	dueSessions  = "SELECT id::text FROM session WHERE state <> 'ended' AND due <= $1 ORDER BY due LIMIT $2"
)

// ByID returns a session.
func (s *Sessions) ByID(ctx context.Context, id wire.ID) (*session.Session, error) {
	return s.find(ctx, sessionByID, string(id))
}

// ByKey returns the session whose agent program has the key with a thumbprint.
func (s *Sessions) ByKey(ctx context.Context, thumbprint string) (*session.Session, error) {
	if thumbprint == "" {
		return nil, session.ErrUnknown
	}
	return s.find(ctx, sessionByKey, thumbprint)
}

// find returns the session that a statement finds.
func (s *Sessions) find(ctx context.Context, statement, name string) (*session.Session, error) {
	var found *session.Session
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		var err error
		found, err = one(ctx, tx, statement, name)
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// one returns the session that a statement finds, or ErrUnknown.
func one(ctx context.Context, tx pgx.Tx, statement, name string) (*session.Session, error) {
	var content []byte
	var revision int64
	err := tx.QueryRow(ctx, statement, name).Scan(&content, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, session.ErrUnknown
	}
	if err != nil {
		return nil, err
	}
	return read(content, revision)
}

// read returns a session as it was written.
func read(content []byte, revision int64) (*session.Session, error) {
	found := &session.Session{Revision: revision}
	if err := json.Unmarshal(content, found); err != nil {
		return nil, fmt.Errorf("session in the database: %w", err)
	}
	return found, nil
}

// Definition returns what the brief of a session says about its agent.
func (s *Sessions) Definition(ctx context.Context, hash wire.Hash) (jsontext.Value, error) {
	var content []byte
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, definitionOf, string(hash)).Scan(&content)
	})
	return content, err
}

// Steps returns the steps of a session that have changed after a revision, by their numbers.
func (s *Sessions) Steps(ctx context.Context, id wire.ID, revision int64) ([]session.Step, error) {
	return list[session.Step](ctx, s, stepsAfter, string(id), revision)
}

// News returns what the agent program was told after a number.
func (s *Sessions) News(ctx context.Context, id wire.ID, number int) ([]session.News, error) {
	return list[session.News](ctx, s, newsAfter, string(id), number)
}

// list returns what a statement finds, from its JSON form.
func list[T any](ctx context.Context, from *Sessions, statement string, arguments ...any) ([]T, error) {
	var found []T
	err := from.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, arguments...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (T, error) {
			var each T
			var content []byte
			if err := row.Scan(&content); err != nil {
				return each, err
			}
			return each, json.Unmarshal(content, &each)
		})
		return err
	})
	return found, err
}

// Due returns sessions whose time is over, the oldest first.
func (s *Sessions) Due(ctx context.Context, now time.Time, most int) ([]wire.ID, error) {
	return s.ids(ctx, dueSessions, now, most)
}

// Link is something at another component to which a session can belong.
type Link int

// The links.
const (
	Agent Link = iota
	Delegation
	Runtime
	Grant
	Declaration
)

// linked has the condition for each link.
var linked = map[Link]string{
	Agent:       "agent = $1",
	Delegation:  "delegation = $1::uuid",
	Runtime:     "runtime = $1::uuid",
	Grant:       "task_grant = $1::uuid",
	Declaration: "pending @> ARRAY[$1::uuid]",
}

// With returns the sessions that have not ended and belong to something with a name.
func (s *Sessions) With(ctx context.Context, link Link, name string) ([]wire.ID, error) {
	return s.ids(ctx, "SELECT id::text FROM session WHERE state <> 'ended' AND "+linked[link], name)
}

// ids returns the sessions that a statement finds.
func (s *Sessions) ids(ctx context.Context, statement string, arguments ...any) ([]wire.ID, error) {
	var found []wire.ID
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, statement, arguments...)
		if err != nil {
			return err
		}
		found, err = pgx.CollectRows(rows, pgx.RowTo[wire.ID])
		return err
	})
	return found, err
}
