// Sign-ins that wait for the browser to come back.

package postgres

import (
	"context"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// The statements about attempts. Every new one takes some expired ones out, so that the table stays as
// small as the number of people who are signing in.
const (
	putAttempt = `INSERT INTO attempt (state_hash, browser_hash, content_key, content_wrapped, content, expires)
VALUES ($1, $2, $3, $4, $5, now() + make_interval(secs => $6))`
	takeAttempt = `DELETE FROM attempt WHERE state_hash = $1 AND browser_hash = $2
RETURNING content_key, content_wrapped, content, expires > now()`
	dropAttempts = `DELETE FROM attempt WHERE state_hash IN (
  SELECT state_hash FROM attempt WHERE expires <= now() LIMIT 100 FOR UPDATE SKIP LOCKED)`
)

// Attempts implements signin.Attempts.
type Attempts struct {
	store *store.Store
	box   *keys.Box
}

// NewAttempts returns the attempts in a database. The box seals them.
func NewAttempts(database *store.Store, box *keys.Box) *Attempts {
	return &Attempts{store: database, box: box}
}

// Put implements signin.Attempts.
func (a *Attempts) Put(ctx context.Context, state, browser string, attempt signin.Attempt) error {
	content, err := json.Marshal(attempt)
	if err != nil {
		return fmt.Errorf("content of an attempt: %w", err)
	}
	sealed, err := a.box.Seal(ctx, content, placeOf(state))
	if err != nil {
		return err
	}
	return a.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, dropAttempts); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, putAttempt, hashed(state), hashed(browser),
			string(sealed.Key), sealed.Wrapped, sealed.Data, signin.AttemptLife.Seconds())
		return err
	})
}

// Take returns the attempt behind both values and forgets it, or nil when there is none or it has
// expired.
func (a *Attempts) Take(ctx context.Context, state, browser string) (*signin.Attempt, error) {
	var sealed keys.Sealed
	var good bool
	err := a.store.Write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, takeAttempt, hashed(state), hashed(browser)).Scan(
			&sealed.Key, &sealed.Wrapped, &sealed.Data, &good)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil || !good {
		return nil, err
	}
	content, err := a.box.Open(ctx, sealed, placeOf(state))
	if err != nil {
		return nil, err
	}
	var attempt signin.Attempt
	if err := json.Unmarshal(content, &attempt); err != nil {
		return nil, fmt.Errorf("content of an attempt: %w", err)
	}
	return &attempt, nil
}

// placeOf binds a sealed attempt to its row.
func placeOf(state string) string {
	return "attempt/" + hex.EncodeToString(hashed(state))
}
