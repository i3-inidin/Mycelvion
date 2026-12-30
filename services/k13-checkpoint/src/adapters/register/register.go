// Package register keeps the checkpoints in PostgreSQL (K13 LLD 4.1), in a database that the acceptor
// cannot reach.
package register

import (
	"context"
	"embed"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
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

// Latest implements checkpoints.Register.
func (r *Register) Latest(ctx context.Context) (checkpoints.Signed, error) {
	var found checkpoints.Signed
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = latest(ctx, tx)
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
			last, err := latest(ctx, tx)
			if err != nil {
				return err
			}
			epoch = last.Epoch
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
func (r *Register) Add(ctx context.Context, after checkpoints.Tree, next checkpoints.Signed) error {
	root, err := next.Root.Bytes()
	if err != nil {
		return fmt.Errorf("root: %w", err)
	}
	err = r.store.Write(ctx, func(tx pgx.Tx) error {
		// Whoever comes second waits here and then finds the checkpoint of the first.
		if _, err := tx.Exec(ctx, "LOCK TABLE checkpoints IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		last, err := latest(ctx, tx)
		if err != nil && !errors.Is(err, checkpoints.ErrNotFound) {
			return err
		}
		if last.Tree != after {
			return checkpoints.ErrOvertaken
		}
		names, err := name(ctx, tx, next.Keys)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO checkpoints (epoch, size, root, note, created, classical, post_quantum)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			next.Epoch, next.Size, root, next.Note, next.Created.Time, names[0], names[1])
		return err
	})
	if err != nil {
		return fmt.Errorf("add the checkpoint of size %d: %w", next.Size, err)
	}
	return nil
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

// latest returns the last checkpoint of the last epoch.
func latest(ctx context.Context, tx pgx.Tx) (checkpoints.Signed, error) {
	return read(ctx, tx, "ORDER BY c.epoch DESC, c.size DESC LIMIT 1")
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
