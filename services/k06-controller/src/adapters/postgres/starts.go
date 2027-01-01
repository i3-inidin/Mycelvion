// A new session: once for each request, and only when there is a place for it.

package postgres

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

const (
	// oneStart lets starts wait for each other, so that two of them cannot take the same place.
	oneStart = "SELECT pg_advisory_xact_lock(hashtext('k06.start'))"
	busy     = `SELECT count(*) FILTER (WHERE deployment = nullif($1, '')::uuid),
  count(*) FILTER (WHERE mode = ANY ($2) AND area = $3), count(*) FILTER (WHERE mode = ANY ($2)), count(*)
FROM session WHERE state <> 'ended'`

	insertDefinition = "INSERT INTO definition (hash, content) VALUES ($1, $2) ON CONFLICT DO NOTHING"
	insertSession    = `INSERT INTO session (id, starter, request, request_hash, definition, state, mode, area,
  agent, deployment, person, delegation, run, started, due, revision, content)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, nullif($10, '')::uuid, $11, nullif($12, '')::uuid, $13, $14, $15,
  $16, $17)`
	sessionOfRequest = "SELECT content, revision, request_hash FROM session WHERE starter = $1 AND request = $2"
)

// Start keeps a new session, and returns it. When the same request has started one before, that one
// comes back, and the second result is false.
func (s *Sessions) Start(ctx context.Context, start session.Start) (*session.Session, bool, error) {
	said, err := s.seal(ctx, start.Texts)
	if err != nil {
		return nil, false, err
	}
	kept := start.Session
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, oneStart); err != nil {
			return err
		}
		before, err := startedBefore(ctx, tx, start)
		if err != nil {
			return err
		}
		if before != nil {
			kept = before
			return nil
		}
		if err = hasPlace(ctx, tx, start); err != nil {
			return err
		}
		return insert(ctx, tx, start, said)
	})
	if err != nil {
		return nil, false, err
	}
	return kept, kept == start.Session, nil
}

// startedBefore returns the session that the same request has started before, if there is one.
func startedBefore(ctx context.Context, tx pgx.Tx, start session.Start) (*session.Session, error) {
	var content []byte
	var revision int64
	var hash string
	row := tx.QueryRow(ctx, sessionOfRequest, start.Starter.String(), start.Order.Key)
	err := row.Scan(&content, &revision, &hash)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, err
	case hash != string(start.Order.Hash):
		return nil, session.ErrOtherRequest
	}
	return read(content, revision)
}

// hasPlace returns session.ErrFull when there is no place for one more session.
func hasPlace(ctx context.Context, tx pgx.Tx, start session.Start) error {
	beside := []string{string(session.Interactive), string(session.Workflow)}
	if start.Mode == session.Triggered || start.Mode == session.Test {
		beside = []string{string(start.Mode)}
	}
	var deployment, area, all, total int
	err := tx.QueryRow(ctx, busy, string(start.Deployment), beside, string(start.Area)).
		Scan(&deployment, &area, &all, &total)
	if err != nil {
		return err
	}
	for _, place := range []struct{ taken, most int }{
		{deployment, start.Places.Deployment}, {area, start.Places.Area}, {all, start.Places.All},
		{total, start.Places.Total},
	} {
		if place.most > 0 && place.taken >= place.most {
			return session.ErrFull
		}
	}
	return nil
}

// insert writes a new session.
func insert(ctx context.Context, tx pgx.Tx, start session.Start, said []sealed) error {
	made := start.Session
	made.Revision = 1
	content, err := json.Marshal(made)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	due, _ := made.Due()
	batch := &pgx.Batch{}
	batch.Queue(insertDefinition, string(made.Definition), []byte(start.Definition))
	batch.Queue(insertSession, string(made.ID), made.Starter.String(), start.Order.Key,
		string(start.Order.Hash), string(made.Definition), string(made.State), string(made.Mode),
		string(made.Area), string(made.Agent), string(made.Deployment), string(made.Person),
		string(made.Delegation), string(made.Run), made.Started, due, made.Revision, content)
	for _, each := range said {
		batch.Queue(insertSaid, each.id, string(made.ID), each.content)
	}
	return tx.SendBatch(ctx, batch).Close()
}
