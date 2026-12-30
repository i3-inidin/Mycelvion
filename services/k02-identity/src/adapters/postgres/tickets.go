// What belongs to the values in the browsers of people (K02 LLD part 4, 3).

package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
)

// The statements about tickets. Every new ticket takes some expired ones out, so that the table stays
// as small as the number of people who are signing in; no instance waits for another one to do it.
const (
	putTicket = `INSERT INTO ticket (kind, value_hash, content, expires)
VALUES ($1, $2, $3, now() + make_interval(secs => $4))`
	takeTicket = `DELETE FROM ticket WHERE kind = $1 AND value_hash = $2
RETURNING content, expires > now()`
	dropTickets = `DELETE FROM ticket WHERE (kind, value_hash) IN (
  SELECT kind, value_hash FROM ticket WHERE expires <= now() LIMIT 100 FOR UPDATE SKIP LOCKED)`
)

// Tickets implements signin.Tickets.
type Tickets struct{ store *store.Store }

// NewTickets returns the tickets in a database.
func NewTickets(database *store.Store) *Tickets {
	return &Tickets{store: database}
}

// Put implements signin.Tickets.
func (t *Tickets) Put(ctx context.Context, ticket signin.Ticket) error {
	content, err := json.Marshal(ticket.Content)
	if err != nil {
		return fmt.Errorf("content of a ticket: %w", err)
	}
	return t.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, dropTickets); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, putTicket, string(ticket.Kind), hashed(ticket.Value), content, ticket.Life.Seconds())
		return err
	})
}

// Take implements signin.Tickets.
func (t *Tickets) Take(ctx context.Context, kind signin.Kind, value string, content any) (bool, error) {
	var text []byte
	var good bool
	err := t.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, takeTicket, string(kind), hashed(value)).Scan(&text, &good)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil || !good {
		return false, err
	}
	if err := json.Unmarshal(text, content); err != nil {
		return false, fmt.Errorf("content of a ticket: %w", err)
	}
	return true, nil
}

// hashed returns what the database knows of a value. The values are random and long, so nobody can
// find one by its hash.
func hashed(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}
