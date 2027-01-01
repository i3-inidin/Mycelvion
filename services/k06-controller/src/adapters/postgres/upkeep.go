// What the upkeep of sessions needs: what ended ones have left open, and what K06 may not keep any longer.

package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// slowest is the longest time between two attempts to close something.
const slowest = time.Minute

const (
	runningSessions = "SELECT id::text FROM session WHERE state <> 'ended' AND mode = $1"
	// Another instance that closes something at the moment has a lock on it.
	nextClosing = `SELECT id, kind, name, outcome, tries FROM closing WHERE next_try <= $1
ORDER BY next_try, id LIMIT 1 FOR UPDATE SKIP LOCKED`
	deleteClosing = "DELETE FROM closing WHERE id = $1"
	laterClosing  = "UPDATE closing SET tries = tries + 1, next_try = $2 WHERE id = $1"
	oldestClosing = "SELECT min(s.ended) FROM closing c JOIN session s ON s.id = c.session"

	neededSessions = `SELECT id::text FROM session s WHERE id = ANY ($1::text[]::uuid[])
  AND (state <> 'ended' OR EXISTS (SELECT 1 FROM closing WHERE session = s.id))`
	forgetSessions = `DELETE FROM session WHERE id = ANY (ARRAY(SELECT id FROM session s
  WHERE state = 'ended' AND mode = $1 AND ended < $2 AND NOT EXISTS (SELECT 1 FROM closing WHERE session = s.id)
  ORDER BY ended LIMIT $3))`
	forgetDefinitions = `DELETE FROM definition d WHERE NOT EXISTS (SELECT 1 FROM session WHERE definition = d.hash)`
)

// Running returns the sessions of a mode that have not ended.
func (s *Sessions) Running(ctx context.Context, mode session.Mode) ([]wire.ID, error) {
	return s.ids(ctx, runningSessions, string(mode))
}

// Close implements upkeep.Sessions. The thing stays locked as long as the work lasts, so no other instance does
// the same.
func (s *Sessions) Close(
	ctx context.Context, work func(ctx context.Context, left session.Closing) error,
) (found bool, err error) {
	var fault error
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		var id int64
		var tries int
		var kind string
		var left session.Closing
		err := tx.QueryRow(ctx, nextClosing, s.Now()).Scan(&id, &kind, &left.Name, &left.Outcome, &tries)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found, left.Kind = true, session.ClosingKind(kind)
		if fault = work(ctx, left); fault == nil {
			_, err = tx.Exec(ctx, deleteClosing, id)
			return err
		}
		fault = fmt.Errorf("closing of %s %s: %w", left.Kind, left.Name, fault)
		_, err = tx.Exec(ctx, laterClosing, id, s.Now().Add(pause(tries)))
		return err
	})
	return found, errors.Join(err, fault)
}

// pause returns how long a thing waits after so many failed attempts before the last one: 1, 2, 4 seconds and so on.
func pause(tries int) time.Duration {
	if tries >= 6 {
		return slowest
	}
	return time.Second << tries
}

// Open implements upkeep.Sessions.
func (s *Sessions) Open(ctx context.Context) (time.Time, error) {
	var since *time.Time
	err := s.database.Read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, oldestClosing).Scan(&since)
	})
	if err != nil || since == nil {
		return time.Time{}, err
	}
	return *since, nil
}

// Needed implements upkeep.Sessions.
func (s *Sessions) Needed(ctx context.Context, ids []wire.ID) ([]wire.ID, error) {
	return s.ids(ctx, neededSessions, texts(ids))
}

// Forget implements upkeep.Sessions. A definition goes with its last session. No session begins meanwhile, because
// it could be about a definition that is just being deleted.
func (s *Sessions) Forget(
	ctx context.Context, mode session.Mode, before time.Time, most int,
) (gone int, err error) {
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, oneStart); err != nil {
			return err
		}
		deleted, err := tx.Exec(ctx, forgetSessions, string(mode), before, most)
		if err != nil || deleted.RowsAffected() == 0 {
			return err
		}
		gone = int(deleted.RowsAffected())
		_, err = tx.Exec(ctx, forgetDefinitions)
		return err
	})
	return gone, err
}
