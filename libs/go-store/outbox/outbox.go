// Package outbox sends messages that belong to a change of the database: they are written in the
// same transaction and sent afterwards, in their order and at least once. What a message means, and
// where it goes, is up to the unit. A message can lead to a next one, such as an entry of the
// evidence chain to the event that carries its reference.
package outbox

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// batch bounds the messages one transaction sends.
	batch = 100
	// pause is the time between two rounds when nobody asks for one, and after a failure.
	pause = time.Second
)

// Message is one message.
type Message struct {
	// ID stays the same when a message is sent again; receivers recognise a repeat by it.
	ID      wire.ID
	Kind    string
	Content []byte
	// Created is set when the message is read.
	Created time.Time
}

// Put adds a message to the transaction of a change.
func Put(ctx context.Context, tx pgx.Tx, message Message) error {
	_, err := tx.Exec(ctx, "INSERT INTO outbox (id, kind, content) VALUES ($1, $2, $3)",
		string(message.ID), message.Kind, message.Content)
	return err
}

// Since returns since when the oldest message of a kind waits, or the zero time when none does.
func Since(ctx context.Context, tx pgx.Tx, kind string) (time.Time, error) {
	var created time.Time
	err := tx.QueryRow(ctx,
		"SELECT created FROM outbox WHERE kind = $1 ORDER BY sequence LIMIT 1", kind).Scan(&created)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return created, err
}

// Relay sends the messages of one database. Several instances may run; one of them sends at a time.
type Relay struct {
	store *store.Store
	// kind is the only kind of messages this relay sends; empty means every kind.
	kind string
	take func(ctx context.Context, tx pgx.Tx, message Message) error
	log  *slog.Logger
	// age is how long the oldest message waits that could not be sent.
	age telemetry.Gauge

	mu sync.Mutex

	state  sync.Mutex
	waits  time.Time
	reason error
}

// NewRelay returns a relay that sends messages of every kind with the given function.
func NewRelay(from *store.Store, log *slog.Logger, send func(ctx context.Context, message Message) error) *Relay {
	return NewStep(from, log, "", func(ctx context.Context, _ pgx.Tx, message Message) error {
		return send(ctx, message)
	})
}

// NewStep returns a relay for the messages of one kind; those of other kinds neither wait for it nor
// hold it up. It works in the transaction that removes the message, so what take writes there, such
// as the next message, exists exactly when the message is gone. What take does elsewhere can happen
// again.
func NewStep(
	from *store.Store, log *slog.Logger, kind string,
	take func(ctx context.Context, tx pgx.Tx, message Message) error,
) *Relay {
	age := from.Telemetry().Gauge("outbox.age", "s", telemetry.Kind)
	return &Relay{store: from, kind: kind, take: take, log: log, age: age}
}

// Run sends what Flush has left over, until the context ends.
func (r *Relay) Run(ctx context.Context) error {
	failing := false
	for ctx.Err() == nil {
		err := r.Flush(ctx)
		if err != nil && !failing && ctx.Err() == nil {
			r.log.Warn("messages of the outbox wait", "error", err)
		}
		failing = err != nil
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return nil
}

// Flush sends everything of its kind that is in the outbox now. When it returns nil, the messages of
// every transaction that ended before the call are sent. An error is that of the message that could
// not be sent; it and all later ones wait.
func (r *Relay) Flush(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		sent, err := r.round(ctx)
		if err != nil || sent < batch {
			return err
		}
	}
}

// Waiting returns since when the oldest message waits and why; it is a condition for health.
func (r *Relay) Waiting() error {
	r.state.Lock()
	defer r.state.Unlock()
	if r.reason == nil {
		return nil
	}
	return fmt.Errorf("messages wait since %s: %w", r.waits.UTC().Format(time.RFC3339), r.reason)
}

// round sends one batch and deletes what was sent. The rows are locked meanwhile, so another
// instance waits and then finds the next ones.
func (r *Relay) round(ctx context.Context) (int, error) {
	sent := 0
	var failure error
	err := r.store.Write(ctx, func(tx pgx.Tx) error {
		messages, err := oldest(ctx, tx, r.kind)
		if err != nil {
			return err
		}
		for _, message := range messages {
			if failure = r.one(ctx, tx, message); failure != nil {
				r.note(message.Created, failure)
				break
			}
			sent++
		}
		return nil
	})
	if err == nil && failure == nil {
		r.note(time.Time{}, nil)
	}
	if err != nil {
		return sent, err
	}
	return sent, failure
}

// one removes a message and sends it. A failure undoes only what belongs to this message, so those
// before it stay sent.
func (r *Relay) one(ctx context.Context, tx pgx.Tx, message Message) error {
	return pgx.BeginFunc(ctx, tx, func(part pgx.Tx) error {
		if _, err := part.Exec(ctx, "DELETE FROM outbox WHERE id = $1", string(message.ID)); err != nil {
			return err
		}
		return r.take(ctx, part, message)
	})
}

// note keeps the state for Waiting, and reports how long the oldest message waits.
func (r *Relay) note(since time.Time, reason error) {
	waited := 0.0
	if reason != nil {
		// The clock of the database can be ahead.
		waited = max(0, time.Since(since).Seconds())
	}
	r.age.Set(waited, cmp.Or(r.kind, "all"))
	r.state.Lock()
	defer r.state.Unlock()
	r.waits, r.reason = since, reason
}

// oldest reads and locks the first messages of a kind, or of all.
func oldest(ctx context.Context, tx pgx.Tx, kind string) ([]Message, error) {
	query, arguments := "SELECT id::text, kind, content, created FROM outbox", []any{batch}
	if kind != "" {
		query, arguments = query+" WHERE kind = $2", append(arguments, kind)
	}
	rows, err := tx.Query(ctx, query+" ORDER BY sequence LIMIT $1 FOR UPDATE", arguments...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Message, error) {
		var message Message
		var id string
		err := row.Scan(&id, &message.Kind, &message.Content, &message.Created)
		message.ID = wire.ID(id)
		return message, err
	})
}
