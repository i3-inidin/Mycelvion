// Package postgres keeps drafts with their test sets and test runs in the unit's own database (K08 LLD 7).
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
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

//go:embed migrations/*.sql
var migrations embed.FS

// changesAtOnce bounds the changes that hold a connection to the database. A change waits for other components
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

// Builder is the database of the agent builder. It implements drafts.Records, runs.Store, runs.Calls,
// revalidations.Records and api.Changes.
type Builder struct {
	store     *store.Store
	catalogue *problem.Catalogue
	journal   *journal.Journal
	// testsAtOnce is the number of tests that may be at K06 at the same time.
	testsAtOnce int
	changes     chan struct{}
}

// New returns the agent builder in a database. Every verdict goes through the journal.
func New(
	database *store.Store, catalogue *problem.Catalogue, verdicts *journal.Journal, testsAtOnce int,
) *Builder {
	return &Builder{
		store: database, catalogue: catalogue, journal: verdicts, testsAtOnce: testsAtOnce,
		changes: make(chan struct{}, changesAtOnce),
	}
}

// Once implements api.Changes: the work of a request and its answer are one transaction.
func (b *Builder) Once(
	ctx context.Context, request *server.Request, work func(book revalidations.Book) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := b.inTurn(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, b.catalogue, request, func() (*server.Answer, error) {
			return work(&book{tx: tx, builder: b})
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// Change implements runs.Changes.
func (b *Builder) Change(ctx context.Context, work func(book runs.Book) error) error {
	return b.inTurn(ctx, func(tx pgx.Tx) error { return work(&book{tx: tx, builder: b}) })
}

// inTurn runs the work of a change in a transaction, as soon as there is room for another change.
func (b *Builder) inTurn(ctx context.Context, work func(tx pgx.Tx) error) error {
	select {
	case b.changes <- struct{}{}:
		defer func() { <-b.changes }()
	case <-ctx.Done():
		return fmt.Errorf("wait for the changes before this one: %w", ctx.Err())
	}
	return b.store.Write(ctx, work)
}

// book is the agent builder inside of one transaction. It implements revalidations.Book.
type book struct {
	tx      pgx.Tx
	builder *Builder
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

// texts returns identifiers as the texts that they are in the database.
func texts(of []wire.ID) []string {
	made := make([]string, len(of))
	for index, id := range of {
		made[index] = string(id)
	}
	return made
}

// all returns everything that a query finds.
func all[T any](
	ctx context.Context, tx pgx.Tx, read pgx.RowToFunc[T], query string, arguments ...any,
) ([]T, error) {
	rows, err := tx.Query(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, read)
}
