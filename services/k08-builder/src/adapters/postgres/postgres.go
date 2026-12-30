// Package postgres keeps drafts with their test sets in the unit's own database (K08 LLD 7).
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
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
)

//go:embed migrations/*.sql
var migrations embed.FS

// changesAtOnce bounds the changes that hold a connection to the database. A change waits for K03 and K04
// while it has one; further changes queue, so that readers always find a free connection.
const changesAtOnce = 4

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects the unit with its database and brings the schema to this version. Without its database K08
// knows no draft and no test run, so that is a halt.
func Open(ctx context.Context, base *unit.Base) (*store.Store, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	return store.Open(ctx, base, steps, "halted.provider")
}

// Builder is the database of the agent builder. It implements drafts.Records and api.Changes.
type Builder struct {
	store     *store.Store
	catalogue *problem.Catalogue
	changes   chan struct{}
}

// New returns the agent builder in a database.
func New(database *store.Store, catalogue *problem.Catalogue) *Builder {
	return &Builder{store: database, catalogue: catalogue, changes: make(chan struct{}, changesAtOnce)}
}

// Once implements api.Changes: the work of a request and its answer are one transaction.
func (b *Builder) Once(
	ctx context.Context, request *server.Request, work func(book drafts.Book) (*server.Answer, error),
) (*server.Answer, error) {
	select {
	case b.changes <- struct{}{}:
		defer func() { <-b.changes }()
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for the changes before this one: %w", ctx.Err())
	}
	var answer *server.Answer
	err := b.store.Write(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, b.catalogue, request, func() (*server.Answer, error) {
			return work(&book{tx: tx})
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// book is the agent builder inside of one transaction. It implements drafts.Book.
type book struct {
	tx pgx.Tx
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
