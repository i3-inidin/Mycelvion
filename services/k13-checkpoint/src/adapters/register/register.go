// Package register keeps the checkpoints in PostgreSQL (K13 LLD 4.1), in a database that the acceptor
// cannot reach.
package register

import (
	"bytes"
	"context"
	"embed"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/stamps"
)

//go:embed migrations/*.sql
var files embed.FS

// Register implements checkpoints.Register.
type Register struct {
	store *store.Store
}

// Open connects to the database of the unit and brings its tables to the version of the program.
func Open(ctx context.Context, base *unit.Base) (*Register, error) {
	migrations, err := fs.Sub(files, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	opened, err := store.Open(ctx, base, migrations, "")
	if err != nil {
		return nil, err
	}
	return &Register{opened}, nil
}

// Last implements checkpoints.Register.
func (r *Register) Last(ctx context.Context, of checkpoints.Which) (checkpoints.Signed, error) {
	var found checkpoints.Signed
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = last(ctx, tx, of)
		return err
	})
	if err != nil {
		return checkpoints.Signed{}, fmt.Errorf("last checkpoint: %w", err)
	}
	return found, nil
}

// Find implements checkpoints.Register.
func (r *Register) Find(ctx context.Context, epoch, size uint64) (checkpoints.Signed, error) {
	var found checkpoints.Signed
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		if epoch == 0 {
			newest, err := last(ctx, tx, checkpoints.Which{})
			if err != nil {
				return err
			}
			epoch = newest.Epoch
		}
		found, err = read(ctx, tx, "WHERE c.epoch = $1 AND c.size = $2", epoch, size)
		return err
	})
	if err != nil {
		return checkpoints.Signed{}, fmt.Errorf("checkpoint of size %d: %w", size, err)
	}
	return found, nil
}

// Add implements checkpoints.Register.
func (r *Register) Add(
	ctx context.Context, after checkpoints.Tree, next checkpoints.Signed, changes ...checkpoints.KeyChange,
) error {
	err := r.follow(ctx, after, func(tx pgx.Tx) error {
		if err := insert(ctx, tx, next, ""); err != nil {
			return err
		}
		return put(ctx, tx, entriesOf(changes))
	})
	if err != nil {
		return fmt.Errorf("add the checkpoint of size %d: %w", next.Size, err)
	}
	return nil
}

// entriesOf returns the entries about changes of the key.
func entriesOf(changes []checkpoints.KeyChange) []stamps.Entry {
	entries := make([]stamps.Entry, len(changes))
	for index, change := range changes {
		entries[index] = stamps.Entry{Type: checkpoints.KeyChangeType, Fields: change}
	}
	return entries
}

// follow makes a change if the last checkpoint is still that of a tree. Whoever comes second waits here, and then
// finds the checkpoint of the first.
func (r *Register) follow(ctx context.Context, after checkpoints.Tree, change func(tx pgx.Tx) error) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "LOCK TABLE checkpoints IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		newest, err := last(ctx, tx, checkpoints.Which{})
		if err != nil && !errors.Is(err, checkpoints.ErrNotFound) {
			return err
		}
		if newest.Tree != after {
			return checkpoints.ErrOvertaken
		}
		return change(tx)
	})
}

// Keep implements checkpoints.Register. A time stamp is one over a note, so it is only added to the note it
// came with.
func (r *Register) Keep(ctx context.Context, known checkpoints.Known) error {
	err := r.store.Write(ctx, func(tx pgx.Tx) error {
		if err := insert(ctx, tx, known.Signed, " ON CONFLICT DO NOTHING"); err != nil {
			return err
		}
		kept, err := read(ctx, tx, "WHERE c.epoch = $1 AND c.size = $2", known.Epoch, known.Size)
		if err != nil {
			return err
		}
		if kept.Root != known.Root {
			return fmt.Errorf("%w: another tree of that size was signed as well", checkpoints.ErrContradiction)
		}
		if known.Token == nil || !bytes.Equal(kept.Note, known.Note) {
			return nil
		}
		_, err = tx.Exec(ctx, `INSERT INTO stamps (epoch, size, provider, token, stamped, received)
			VALUES ($1, $2, $3, $4, $5, $5) ON CONFLICT DO NOTHING`,
			known.Epoch, known.Size, known.Provider, known.Token, known.Stamped.Time)
		return err
	})
	if err != nil {
		return fmt.Errorf("keep the checkpoint of size %d: %w", known.Size, err)
	}
	return nil
}

// insert writes a checkpoint and its keys into the tables. The end of the statement says what happens when
// there is one of that size.
func insert(ctx context.Context, tx pgx.Tx, next checkpoints.Signed, otherwise string) error {
	root, err := next.Root.Bytes()
	if err != nil {
		return fmt.Errorf("root: %w", err)
	}
	names, err := name(ctx, tx, next.Keys)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO checkpoints (epoch, size, root, note, created, classical, post_quantum)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`+otherwise,
		next.Epoch, next.Size, root, next.Note, next.Created.Time, names[0], names[1])
	return err
}

// name keeps the two keys of a checkpoint and returns their names in the table.
func name(ctx context.Context, tx pgx.Tx, keys []jose.PublicKey) ([]string, error) {
	if len(keys) != 2 {
		return nil, fmt.Errorf("a checkpoint has two keys, not %d", len(keys))
	}
	names := make([]string, len(keys))
	for index, key := range keys {
		encoded, err := json.Marshal(key)
		if err != nil {
			return nil, fmt.Errorf("write key %.120q: %w", key.KeyID, err)
		}
		names[index] = key.Thumbprint()
		_, err = tx.Exec(ctx, "INSERT INTO keys (thumbprint, jwk) VALUES ($1, $2) ON CONFLICT DO NOTHING",
			names[index], string(encoded))
		if err != nil {
			return nil, err
		}
	}
	return names, nil
}

// last returns the last checkpoint of those that are looked at. The pair of epoch and size lets the search begin
// where the first one can be.
func last(ctx context.Context, tx pgx.Tx, of checkpoints.Which) (checkpoints.Signed, error) {
	epoch, within := of.Epoch, of.Within
	if epoch == 0 {
		epoch = math.MaxInt64
	}
	if within == 0 {
		within = math.MaxInt64
	}
	var until *time.Time
	if !of.Until.IsZero() {
		until = &of.Until.Time
	}
	return read(ctx, tx, `WHERE (c.epoch, c.size) <= ($1, $2) AND c.size <= $2 AND c.epoch >= $3
		AND (NOT $4 OR EXISTS (SELECT FROM stamps s WHERE s.epoch = c.epoch AND s.size = c.size
			AND s.stamped <= coalesce($5, 'infinity'::timestamptz)))
		ORDER BY c.epoch DESC, c.size DESC LIMIT 1`, epoch, within, of.Epoch, of.Stamped, until)
}

// read returns the checkpoint that a condition selects.
func read(ctx context.Context, tx pgx.Tx, condition string, values ...any) (checkpoints.Signed, error) {
	var found checkpoints.Signed
	var root []byte
	var created time.Time
	var classical, postQuantum string
	err := tx.QueryRow(ctx, `SELECT c.epoch, c.size, c.root, c.note, c.created, one.jwk, other.jwk
		FROM checkpoints c
		JOIN keys one ON one.thumbprint = c.classical
		JOIN keys other ON other.thumbprint = c.post_quantum `+condition, values...).
		Scan(&found.Epoch, &found.Size, &root, &found.Note, &created, &classical, &postQuantum)
	if errors.Is(err, pgx.ErrNoRows) {
		return checkpoints.Signed{}, checkpoints.ErrNotFound
	}
	if err != nil {
		return checkpoints.Signed{}, err
	}
	found.Root, found.Created = wire.Hash("sha256:"+hex.EncodeToString(root)), wire.At(created)
	found.Keys = make([]jose.PublicKey, 2)
	for index, encoded := range []string{classical, postQuantum} {
		if err := json.Unmarshal([]byte(encoded), &found.Keys[index]); err != nil {
			return checkpoints.Signed{}, fmt.Errorf("read a key: %w", err)
		}
	}
	return found, nil
}
