// The time stamps, in the same database as the checkpoints they are about.

package register

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

// Stamps implements stamps.Register.
type Stamps struct {
	store *store.Store
}

// Stamps returns the time stamps of the checkpoints in this register.
func (r *Register) Stamps() *Stamps {
	return &Stamps{r.store}
}

// Relay returns who sends the entries that came with a change.
func (s *Stamps) Relay(log *slog.Logger, send func(context.Context, outbox.Message) error) *outbox.Relay {
	return outbox.NewRelay(s.store, log, send)
}

// State implements stamps.Register.
func (s *Stamps) State(ctx context.Context) (stamps.State, error) {
	var state stamps.State
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if state.Checkpoint, err = latest(ctx, tx); err != nil {
			return unless(err, checkpoints.ErrNotFound)
		}
		state.Stamp, err = stamp(ctx, tx, "ORDER BY epoch DESC, size DESC LIMIT 1")
		if err := unless(err, stamps.ErrNotFound); err != nil {
			return err
		}
		if state.Since, err = waiting(ctx, tx, state); err != nil {
			return err
		}
		state.Gap, err = gap(ctx, tx)
		return err
	})
	if err != nil {
		return stamps.State{}, fmt.Errorf("state of the time stamps: %w", err)
	}
	return state, nil
}

// unless returns an error if it is not the expected one.
func unless(err, expected error) error {
	if errors.Is(err, expected) {
		return nil
	}
	return err
}

// waiting returns when the first checkpoint was signed that the last time stamp does not cover, or zero.
func waiting(ctx context.Context, tx pgx.Tx, state stamps.State) (wire.Timestamp, error) {
	covered := uint64(0)
	if state.Stamp.Epoch == state.Checkpoint.Epoch {
		covered = state.Stamp.Size
	}
	var since time.Time
	err := tx.QueryRow(ctx,
		"SELECT created FROM checkpoints WHERE epoch = $1 AND size > $2 ORDER BY size LIMIT 1",
		state.Checkpoint.Epoch, covered).Scan(&since)
	if errors.Is(err, pgx.ErrNoRows) {
		return wire.Timestamp{}, nil
	}
	return wire.At(since), err
}

// gap returns the gap that has not ended, or nil.
func gap(ctx context.Context, tx pgx.Tx) (*stamps.Gap, error) {
	var began time.Time
	var reason string
	err := tx.QueryRow(ctx, "SELECT began, reason FROM gaps WHERE ended IS NULL").Scan(&began, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &stamps.Gap{From: wire.At(began), Reason: stamps.Reason(reason)}, nil
}

// Covering implements stamps.Register.
func (s *Stamps) Covering(ctx context.Context, of checkpoints.Tree) (stamps.Stamp, error) {
	var found stamps.Stamp
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = stamp(ctx, tx, "WHERE epoch = $1 AND size >= $2 ORDER BY size LIMIT 1", of.Epoch, of.Size)
		return err
	})
	if err != nil {
		return stamps.Stamp{}, fmt.Errorf("time stamp for size %d: %w", of.Size, err)
	}
	return found, nil
}

// stamp returns the time stamp that a condition selects.
func stamp(ctx context.Context, tx pgx.Tx, condition string, values ...any) (stamps.Stamp, error) {
	var found stamps.Stamp
	var stamped, received time.Time
	err := tx.QueryRow(ctx, "SELECT epoch, size, provider, token, stamped, received FROM stamps "+condition,
		values...).Scan(&found.Epoch, &found.Size, &found.Provider, &found.Token, &stamped, &received)
	if errors.Is(err, pgx.ErrNoRows) {
		return stamps.Stamp{}, stamps.ErrNotFound
	}
	if err != nil {
		return stamps.Stamp{}, err
	}
	found.Time, found.Received = wire.At(stamped), wire.At(received)
	return found, nil
}

// Add implements stamps.Register.
func (s *Stamps) Add(ctx context.Context, stamp stamps.Stamp, entries ...stamps.Entry) (bool, error) {
	added := false
	err := s.store.Write(ctx, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, `INSERT INTO stamps (epoch, size, provider, token, stamped, received)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (epoch, size) DO NOTHING`,
			stamp.Epoch, stamp.Size, stamp.Provider, stamp.Token, stamp.Time.Time, stamp.Received.Time)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		added = true
		_, err = tx.Exec(ctx, "UPDATE gaps SET ended = $1 WHERE ended IS NULL", stamp.Received.Time)
		if err != nil {
			return err
		}
		return put(ctx, tx, entries)
	})
	if err != nil {
		return false, fmt.Errorf("add the time stamp for size %d: %w", stamp.Size, err)
	}
	return added, nil
}

// Begin implements stamps.Register.
func (s *Stamps) Begin(ctx context.Context, gap stamps.Gap, entries ...stamps.Entry) error {
	err := s.store.Write(ctx, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, "INSERT INTO gaps (began, reason) VALUES ($1, $2) ON CONFLICT DO NOTHING",
			gap.From.Time, string(gap.Reason))
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		return put(ctx, tx, entries)
	})
	if err != nil {
		return fmt.Errorf("add the gap: %w", err)
	}
	return nil
}

// put leaves entries for the relay.
func put(ctx context.Context, tx pgx.Tx, entries []stamps.Entry) error {
	for _, entry := range entries {
		content, err := json.Marshal(entry.Fields)
		if err != nil {
			return fmt.Errorf("write entry %s: %w", entry.Type, err)
		}
		message := outbox.Message{ID: wire.NewID(), Kind: entry.Type, Content: content}
		if err := outbox.Put(ctx, tx, message); err != nil {
			return err
		}
	}
	return nil
}
