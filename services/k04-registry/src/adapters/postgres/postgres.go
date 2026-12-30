// Package postgres keeps the registry in the unit's own database (K04 LLD 2 and 7).
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

//go:embed migrations/*.sql
var migrations embed.FS

// changesAtOnce bounds the changes that hold a connection to the database. A change waits for K03 and
// K13 while it has one; further changes queue, so that readers always find a free connection.
const changesAtOnce = 4

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects the unit with its database and brings the schema to this version. Without its database
// the registry knows nothing, so that is a halt (K04 LLD 3.1).
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "halted.provider")
}

// Registry is the database of the registry. It implements registry.Records, registry.Changes and
// api.Changes.
type Registry struct {
	store     *store.Store
	catalogue *problem.Catalogue
	journal   *journal.Journal
	changes   chan struct{}
}

// New returns the registry in a database. Every change goes through the journal.
func New(database *store.Store, catalogue *problem.Catalogue, changes *journal.Journal) *Registry {
	return &Registry{
		store: database, catalogue: catalogue, journal: changes, changes: make(chan struct{}, changesAtOnce),
	}
}

// Once implements api.Changes: the work of a request, its answer, its proof and its events are one
// transaction.
func (r *Registry) Once(
	ctx context.Context, request *server.Request, work func(book registry.Book) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := r.inTurn(ctx, func(tx pgx.Tx) error {
		made, err := once.Do(ctx, tx, r.catalogue, request, func() (*server.Answer, error) {
			return work(&book{tx: tx, journal: r.journal})
		})
		answer = made
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// Change implements registry.Changes.
func (r *Registry) Change(ctx context.Context, work func(book registry.Book) error) error {
	return r.inTurn(ctx, func(tx pgx.Tx) error { return work(&book{tx: tx, journal: r.journal}) })
}

// inTurn runs a change as one transaction, when there is room for it.
func (r *Registry) inTurn(ctx context.Context, work func(tx pgx.Tx) error) error {
	select {
	case r.changes <- struct{}{}:
		defer func() { <-r.changes }()
	case <-ctx.Done():
		return fmt.Errorf("wait for the changes before this one: %w", ctx.Err())
	}
	return r.store.Write(ctx, work)
}

// book is the registry inside of one transaction. It implements registry.Book.
type book struct {
	tx      pgx.Tx
	journal *journal.Journal
}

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

// all returns what a query finds in all rows.
func all[T any](
	ctx context.Context, tx pgx.Tx, read pgx.RowToFunc[T], query string, arguments ...any,
) ([]T, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, read)
}
