// Changes that somebody asks for over the interface.

package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/once"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

const (
	// changesAtOnce bounds the changes that hold a connection while they wait for K03, K04 or K13;
	// others queue.
	changesAtOnce = 4
	// LeastConnections is how many connections the unit needs that makes such changes: K03 asks K02 back
	// about the person behind a change, and this answer needs a connection as well.
	LeastConnections = 2 * changesAtOnce
)

// Changes carries out requests that change something. It implements api.Changes.
type Changes struct {
	store     *store.Store
	catalogue *problem.Catalogue
	journal   *journal.Journal
	words     *keys.Box
	turns     chan struct{}
}

// NewChanges returns the changes in a database. Each goes through the journal, and what people say in their
// own words is sealed.
func NewChanges(
	database *store.Store, catalogue *problem.Catalogue, records *journal.Journal, words *keys.Box,
) *Changes {
	return &Changes{
		store: database, catalogue: catalogue, journal: records, words: words,
		turns: make(chan struct{}, changesAtOnce),
	}
}

// Once implements api.Changes: the work of a request, its answer, its proof and its events are one
// transaction. It is bounded like every change that can cut something off (see margin).
func (c *Changes) Once(
	ctx context.Context, request *server.Request, work func(book delegations.Book) (*server.Answer, error),
) (*server.Answer, error) {
	select {
	case c.turns <- struct{}{}:
		defer func() { <-c.turns }()
	case <-ctx.Done():
		return nil, fmt.Errorf("wait for the changes before this one: %w", ctx.Err())
	}
	ctx, cancel := context.WithTimeout(ctx, saveTime)
	defer cancel()
	var answer *server.Answer
	err := c.store.Write(ctx, func(tx pgx.Tx) (err error) {
		answer, err = once.Do(ctx, tx, c.catalogue, request, func() (*server.Answer, error) {
			return work(&book{tx: tx, journal: c.journal, words: c.words})
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// book is the database inside of one change.
type book struct {
	tx      pgx.Tx
	journal *journal.Journal
	words   *keys.Box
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
