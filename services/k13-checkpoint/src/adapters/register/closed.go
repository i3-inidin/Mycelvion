// Epochs that have ended, and the change to the next one.

package register

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

// Cross implements checkpoints.Register.
func (r *Register) Cross(ctx context.Context, crossing checkpoints.Crossing) error {
	closed := crossing.Closed
	err := r.follow(ctx, crossing.After, func(tx pgx.Tx) error {
		for _, next := range crossing.Checkpoints {
			if err := insert(ctx, tx, next, " ON CONFLICT DO NOTHING"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO closed (epoch, restored, reached) VALUES ($1, nullif($2::bigint, 0), $3)
			ON CONFLICT DO NOTHING`, closed.Restored.Epoch, closed.Restored.Size, closed.Reached)
		if err != nil {
			return err
		}
		kept, err := ended(ctx, tx, closed.Restored.Epoch)
		if err == nil && kept != closed {
			err = fmt.Errorf("%w: it has ended with %d of %d entries, and now it is said to have ended with %d of %d",
				checkpoints.ErrContradiction, kept.Restored.Size, kept.Reached, closed.Restored.Size, closed.Reached)
		}
		if err != nil {
			return err
		}
		return put(ctx, tx, entriesOf(crossing.Changes))
	})
	if err != nil {
		return fmt.Errorf("close epoch %d: %w", closed.Restored.Epoch, err)
	}
	return nil
}

// Closed implements checkpoints.Register.
func (r *Register) Closed(ctx context.Context, epoch uint64) (checkpoints.Closed, error) {
	var found checkpoints.Closed
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = ended(ctx, tx, epoch)
		return err
	})
	if err != nil {
		return checkpoints.Closed{}, fmt.Errorf("end of epoch %d: %w", epoch, err)
	}
	return found, nil
}

// ended returns how an epoch has ended.
func ended(ctx context.Context, tx pgx.Tx, epoch uint64) (checkpoints.Closed, error) {
	found := checkpoints.Closed{Restored: checkpoints.Tree{Epoch: epoch, Root: checkpoints.Nothing}}
	var root []byte
	err := tx.QueryRow(ctx, `SELECT coalesce(e.restored, 0), e.reached, c.root FROM closed e
		LEFT JOIN checkpoints c ON c.epoch = e.epoch AND c.size = e.restored
		WHERE e.epoch = $1`, epoch).Scan(&found.Restored.Size, &found.Reached, &root)
	if errors.Is(err, pgx.ErrNoRows) {
		return checkpoints.Closed{}, checkpoints.ErrNotFound
	}
	if err != nil {
		return checkpoints.Closed{}, err
	}
	if root != nil {
		found.Restored.Root = wire.Hash("sha256:" + hex.EncodeToString(root))
	}
	return found, nil
}
