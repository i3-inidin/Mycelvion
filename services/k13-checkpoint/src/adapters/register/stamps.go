// The time stamps, in the same database as the checkpoints they are about.

package register

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/outbox"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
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

// Send gives an entry to the evidence chain. The identifier stays the same when it is sent again.
type Send func(ctx context.Context, id wire.ID, entry stamps.Entry) error

// keptEntry is an entry in the outbox, whose kind is the type of the entry. It is sent with the version with which it
// was made (K13 LLD 2.2).
type keptEntry struct {
	Version int            `json:"version"`
	Fields  jsontext.Value `json:"fields"`
}

// Relay returns who sends the entries that came with a change. An entry without a version comes from a release that
// kept the fields alone.
func (s *Stamps) Relay(log *slog.Logger, send Send) *outbox.Relay {
	return outbox.NewRelay(s.store, log, func(ctx context.Context, message outbox.Message) error {
		var entry keptEntry
		if err := json.Unmarshal(message.Content, &entry); err != nil {
			return fmt.Errorf("entry %s in the outbox: %w", message.Kind, err)
		}
		if entry.Version == 0 {
			entry.Fields = message.Content
		}
		return send(ctx, message.ID, stamps.Entry{Type: message.Kind, Version: entry.Version, Fields: entry.Fields})
	})
}

// State implements stamps.Register.
func (s *Stamps) State(ctx context.Context) (stamps.State, error) {
	var state stamps.State
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if state.Checkpoint, err = last(ctx, tx, checkpoints.Which{}); err != nil {
			return unless(err, checkpoints.ErrNotFound)
		}
		state.Stamp, err = stamp(ctx, tx, "ORDER BY epoch DESC, size DESC LIMIT 1")
		if err := unless(err, stamps.ErrNotFound); err != nil {
			return err
		}
		if state.Since, err = waiting(ctx, tx, state.Stamp); err != nil {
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

// waiting returns when the first checkpoint after a time stamp was signed, or zero. It looks at the next two,
// because the checkpoint of what a restore has left is younger than the one behind it.
func waiting(ctx context.Context, tx pgx.Tx, after stamps.Stamp) (wire.Timestamp, error) {
	var since *time.Time
	err := tx.QueryRow(ctx, `SELECT min(created) FROM (
		SELECT created FROM checkpoints WHERE (epoch, size) > ($1, $2) ORDER BY epoch, size LIMIT 2
	) AS those`, after.Epoch, after.Size).Scan(&since)
	if err != nil || since == nil {
		return wire.Timestamp{}, err
	}
	return wire.At(*since), nil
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

// Covering implements stamps.Register. Of an epoch that has ended only the part that came back can still be
// proven, so a time stamp over more than that counts for its own checkpoint alone.
func (s *Stamps) Covering(ctx context.Context, of checkpoints.Tree) (stamps.Stamp, error) {
	var found stamps.Stamp
	err := s.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = stamp(ctx, tx, `WHERE epoch = $1 AND size >= $2 AND (size = $2 OR NOT EXISTS (
			SELECT FROM closed c WHERE c.epoch = stamps.epoch AND stamps.size > coalesce(c.restored, 0)))
			ORDER BY size LIMIT 1`, of.Epoch, of.Size)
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
		kind, known := evidence.Types.EvidenceType(entry.Type)
		if !known {
			return fmt.Errorf("there is no evidence type %s", entry.Type)
		}
		fields, err := json.Marshal(entry.Fields)
		if err != nil {
			return fmt.Errorf("write entry %s: %w", entry.Type, err)
		}
		content, err := json.Marshal(keptEntry{kind.Version, fields})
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
