// Package postgres keeps signals, incidents and rules in the unit's own database (K21 LLD 3).
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

//go:embed migrations/*.sql
var migrations embed.FS

// changesAtOnce bounds the changes of people that hold a connection to the database. A change waits for
// K03 and K13 while it has one; further changes queue, so that readers and signals always find a free
// connection.
const changesAtOnce = 4

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects the unit with its database and brings the schema to this version, with the tables for the
// requests of people. Without its database K21 knows nothing, so that is a halt (K21 LLD 5).
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "halted.provider", privacy.Tables())
}

// Records is the database of K21. It implements desk.Records, desk.Keeper and api.Changes.
type Records struct {
	store     *store.Store
	catalogue *problem.Catalogue
	journal   *journal.Journal
	changes   chan struct{}
}

// New returns the records in a database. Every change goes through the journal.
func New(database *store.Store, catalogue *problem.Catalogue, changes *journal.Journal) *Records {
	return &Records{
		store: database, catalogue: catalogue, journal: changes, changes: make(chan struct{}, changesAtOnce),
	}
}

// Once implements api.Changes: the work of a request, its answer, its proof and its events are one
// transaction.
func (r *Records) Once(
	ctx context.Context, request *server.Request, work func(book desk.Book) (*server.Answer, error),
) (*server.Answer, error) {
	select {
	case r.changes <- struct{}{}:
		defer func() { <-r.changes }()
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for the changes before this one: %w", ctx.Err())
	}
	var answer *server.Answer
	err := r.store.Write(ctx, func(tx pgx.Tx) error {
		made, err := once.Do(ctx, tx, r.catalogue, request, func() (*server.Answer, error) {
			return work(&book{ledger{tx: tx, journal: r.journal}})
		})
		answer = made
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// book is the database inside of a change by a person. It implements desk.Book.
type book struct{ ledger }

// one returns what a query finds in one row, or nil.
func one[T any](
	ctx context.Context, tx pgx.Tx, read pgx.RowToFunc[T], query string, arguments ...any,
) (*T, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectOneRow(rows, read)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// all returns everything a query finds.
func all[T any](
	ctx context.Context, tx pgx.Tx, read pgx.RowToFunc[T], query string, arguments ...any,
) ([]T, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, read)
}
