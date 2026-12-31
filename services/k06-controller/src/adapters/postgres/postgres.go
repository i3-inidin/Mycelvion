// Package postgres keeps the sessions of agents in the database that both units of K06 share (K06 LLD
// 7). A session changes only under a lock on its row, so two instances never decide about it at the
// same time.
package postgres

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

var (
	// ErrUnknown says that there is no such session.
	ErrUnknown = errors.New("there is no such session")
	// ErrFull says that no further session can run at the moment.
	ErrFull = errors.New("too many sessions run at the same time")
	// ErrOtherRequest says that the starter has used the same key for another request before.
	ErrOtherRequest = errors.New("the key of the request was used for another one")
	// ErrKeyInUse says that another session has the key.
	ErrKeyInUse = errors.New("the key belongs to another session")
)

// Box seals what was said in a session; keys.Box does, for the purpose k06.data.
type Box interface {
	Seal(ctx context.Context, value []byte, place string) (keys.Sealed, error)
	Open(ctx context.Context, sealed keys.Sealed, place string) ([]byte, error)
}

// Journal tells others what has happened. What it writes belongs to the transaction of the change.
type Journal interface {
	Tell(ctx context.Context, tx pgx.Tx, changed *session.Session, fact session.Fact) error
}

// Sessions keeps sessions with everything that belongs to them.
type Sessions struct {
	// Now is the clock: time.Now outside of tests.
	Now func() time.Time

	database *store.Store
	box      Box
	journal  Journal
}

// NewSessions returns the sessions in a database that has the schema of Migrations.
func NewSessions(database *store.Store, box Box, journal Journal) *Sessions {
	return &Sessions{Now: time.Now, database: database, box: box, journal: journal}
}

const (
	lockSession = selectSession + "WHERE id = $1 FOR UPDATE"

	updateSession = `UPDATE session SET state = $2, run = $3, runtime = nullif($4, '')::uuid,
  task_grant = nullif($5, '')::uuid, thumbprint = $6, pending = $7::text[]::uuid[], due = $8, ended = $9,
  revision = $10, content = $11 WHERE id = $1`
	keepStep = `INSERT INTO step (session, number, revision, content) VALUES ($1, $2, $3, $4)
ON CONFLICT (session, number) DO UPDATE SET revision = excluded.revision, content = excluded.content`
	insertNews    = "INSERT INTO news (session, number, content) VALUES ($1, $2, $3)"
	insertSaid    = "INSERT INTO said (id, session, sealed) VALUES ($1, $2, $3)"
	insertClosing = "INSERT INTO closing (session, kind, name, outcome, next_try) VALUES ($1, $2, $3, $4, $5)"
)

// Change lets a function change a session under its lock, and keeps the session with everything that
// belongs to the change, and the texts. An error of the function comes back; nothing has changed then,
// unless the session says that the change stays (session.Stays).
func (s *Sessions) Change(
	ctx context.Context, id wire.ID, change func(changed *session.Session) error, texts ...session.Text,
) (*session.Session, error) {
	said, err := s.seal(ctx, texts)
	if err != nil {
		return nil, err
	}
	var changed *session.Session
	var refusal error
	err = s.database.Write(ctx, func(tx pgx.Tx) error {
		found, err := one(ctx, tx, lockSession, string(id))
		if err != nil {
			return err
		}
		if refusal = change(found); refusal != nil && !session.Stays(refusal) {
			return refusal
		}
		found.Revision++
		changed = found
		return s.keep(ctx, tx, found, said)
	})
	if store.Repeats(err, "session_thumbprint") {
		return nil, ErrKeyInUse
	}
	if err != nil {
		return nil, err
	}
	return changed, refusal
}

// keep writes a session that has changed.
func (s *Sessions) keep(ctx context.Context, tx pgx.Tx, changed *session.Session, said []sealed) error {
	writes := changed.Take()
	content, err := json.Marshal(changed)
	if err != nil {
		return fmt.Errorf("session: %w", err)
	}
	id, run, batch := string(changed.ID), changed.Run, &pgx.Batch{}
	if changed.Right.Run != "" {
		run = changed.Right.Run
	}
	due, _ := changed.Due()
	var ended *time.Time
	if changed.State == session.Ended {
		ended = &changed.Ended
	}
	batch.Queue(updateSession, id, string(changed.State), string(run), string(changed.Right.Runtime),
		string(changed.Right.Grant), changed.Room.Key.Thumbprint, texts(changed.Pending), due, ended,
		changed.Revision, content)
	if err = queue(batch, changed, writes, s.Now()); err != nil {
		return err
	}
	for _, each := range said {
		batch.Queue(insertSaid, each.id, id, each.content)
	}
	if err = tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	for _, fact := range writes.Facts {
		if err = s.journal.Tell(ctx, tx, changed, fact); err != nil {
			return err
		}
	}
	return nil
}

// queue adds what belongs to the change of a session.
func queue(batch *pgx.Batch, changed *session.Session, writes session.Writes, now time.Time) error {
	id := string(changed.ID)
	for _, step := range writes.Steps {
		content, err := json.Marshal(step)
		if err != nil {
			return fmt.Errorf("step: %w", err)
		}
		batch.Queue(keepStep, id, step.Number, changed.Revision, content)
	}
	for _, news := range writes.News {
		content, err := json.Marshal(news)
		if err != nil {
			return fmt.Errorf("news: %w", err)
		}
		batch.Queue(insertNews, id, news.Number, content)
	}
	for _, closing := range writes.Closings {
		batch.Queue(insertClosing, id, string(closing.Kind), closing.Name, closing.Outcome, now)
	}
	return nil
}

// texts returns identifiers as the database takes them.
func texts(ids []wire.ID) []string {
	made := make([]string, len(ids))
	for index, id := range ids {
		made[index] = string(id)
	}
	return made
}
