// Package records keeps the metadata of the knowledge layer in the PostgreSQL database that both units
// of K09 use (K09 LLD 1.1 and 2). It stores and finds; what a change means, the units decide.
package records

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
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Database is the metadata of the knowledge layer. Its methods take part in the transaction of the
// Write or Read around them; on their own each has one of its own.
type Database struct {
	Store *store.Store

	catalogue *problem.Catalogue
}

// Migrations returns the steps of the schema.
func Migrations() (fs.FS, error) {
	return fs.Sub(migrations, "migrations")
}

// Open connects a unit of K09 with the database and brings the schema to this version. A library that has
// tables of its own beside it gives them as an option.
func Open(ctx context.Context, base *unit.Base, options ...store.Option) (*Database, error) {
	steps, err := Migrations()
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	opened, err := store.Open(ctx, base, steps, "", options...)
	if err != nil {
		return nil, err
	}
	return New(opened, base.Catalogue), nil
}

// New returns the metadata in a database whose schema is there. The catalogue is that of K09.
func New(opened *store.Store, catalogue *problem.Catalogue) *Database {
	return &Database{Store: opened, catalogue: catalogue}
}

// transaction is the place of the current transaction in a context.
type transaction struct{}

// Within returns the context of a transaction that somebody else has begun in this database. Whatever is
// done with it belongs to that transaction.
func (d *Database) Within(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, transaction{}, tx)
}

// Write runs work as one change: everything it writes is there afterwards, or nothing when it returns an
// error. Inside of another Write it belongs to that one.
func (d *Database) Write(ctx context.Context, work func(ctx context.Context) error) error {
	return d.write(ctx, func(ctx context.Context, _ pgx.Tx) error { return work(ctx) })
}

// Read runs work on one unchanging state of the metadata.
func (d *Database) Read(ctx context.Context, work func(ctx context.Context) error) error {
	return d.read(ctx, func(ctx context.Context, _ pgx.Tx) error { return work(ctx) })
}

// Once carries out a request with an Idempotency-Key one time; a repeat gets the first answer (package
// once). Everything the work writes belongs to the same transaction.
func (d *Database) Once(
	ctx context.Context, request *server.Request, work func(ctx context.Context) (*server.Answer, error),
) (*server.Answer, error) {
	var answer *server.Answer
	err := d.write(ctx, func(ctx context.Context, tx pgx.Tx) error {
		given, err := once.Do(ctx, tx, d.catalogue, request, func() (*server.Answer, error) { return work(ctx) })
		answer = given
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// Put adds a message to the outbox of the current change.
func (d *Database) Put(ctx context.Context, message outbox.Message) error {
	return d.write(ctx, func(ctx context.Context, tx pgx.Tx) error { return outbox.Put(ctx, tx, message) })
}

// write runs work in the current transaction, or in a new one.
func (d *Database) write(ctx context.Context, work func(ctx context.Context, tx pgx.Tx) error) error {
	return d.within(ctx, d.Store.Write, work)
}

// read runs work in the current transaction, or in a new one that changes nothing.
func (d *Database) read(ctx context.Context, work func(ctx context.Context, tx pgx.Tx) error) error {
	return d.within(ctx, d.Store.Read, work)
}

// within runs work in the current transaction or begins one.
func (d *Database) within(
	ctx context.Context, begin func(ctx context.Context, work func(tx pgx.Tx) error) error,
	work func(ctx context.Context, tx pgx.Tx) error,
) error {
	if current, inside := ctx.Value(transaction{}).(pgx.Tx); inside {
		return work(ctx, current)
	}
	return begin(ctx, func(tx pgx.Tx) error { return work(d.Within(ctx, tx), tx) })
}

// lock holds a name for this change; another change that needs the same name waits until this one has
// ended.
func lock(ctx context.Context, tx pgx.Tx, name string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", name)
	return err
}

// one returns nothing instead of an error when a query finds no row.
func one[T any](found T, err error) (*T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}
