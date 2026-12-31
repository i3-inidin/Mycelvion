// Package tree keeps the log of the evidence chain as files on a volume: the entries, the Merkle trees over
// them and their sizes (K13 LLD 1, 6 and 6.1). Tessera writes the files in the layout of C2SP tlog-tiles.
package tree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/transparency-dev/tessera"
	"github.com/transparency-dev/tessera/storage/posix"
)

// never is an interval that no process sees the end of.
const never = 365 * 24 * time.Hour

// Tree is the log of the epoch that takes entries.
type Tree struct {
	Log
	epoch  uint64
	volume *Volume
	size   func(ctx context.Context) (uint64, error)

	// ctx ends the work of Tessera in the background.
	ctx  context.Context
	stop context.CancelFunc
	// turn is taken by work on the log until it has really ended.
	turn chan struct{}
}

// Epoch returns the number of the epoch.
func (t *Tree) Epoch() uint64 {
	return t.epoch
}

// start starts the work of Tessera in the background. Its appender never gets an entry. It removes files that a
// grown tree no longer needs, and for that notes the size in a file called checkpoint, which is no checkpoint
// of K13 (unsigned).
func (t *Tree) start() error {
	_, reader, err := t.appender(t.ctx, tessera.NewAppendOptions().
		WithCheckpointSigner(unsigned{}).WithCheckpointRepublishInterval(0))
	if err != nil {
		return err
	}
	t.size = reader.IntegratedSize
	return nil
}

// appender returns an appender of Tessera with a reader for the size of the log. Tessera panics when
// it cannot lock the log, for example on a volume that has become read-only; here that is an error
// like any other.
func (t *Tree) appender(ctx context.Context, options *tessera.AppendOptions) (
	made *tessera.Appender, reader tessera.LogReader, err error,
) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("the log cannot be locked: %v", cause)
		}
	}()
	driver, err := posix.New(ctx, posix.Config{Path: t.files.Root})
	if err != nil {
		return nil, nil, fmt.Errorf("open the log: %w", err)
	}
	made, _, reader, err = tessera.NewAppender(ctx, driver, options)
	if err != nil {
		return nil, nil, fmt.Errorf("open the log: %w", err)
	}
	return made, reader, nil
}

// Size returns the number of entries, after a proof that the tree contains the one seen before. It
// waits for an append that is still under way.
func (t *Tree) Size(ctx context.Context) (uint64, error) {
	var size uint64
	err := t.alone(ctx, func() (err error) {
		size, err = t.count()
		return err
	})
	if err != nil {
		return 0, err
	}
	return size, nil
}

// count reads the number of entries and remembers the tree they have. As long as a process runs, the
// tree only grows: a new one that does not contain the one before is a contradiction. The first one is
// taken as it is; k13-checkpoint compares it with the trees it has signed (K13 LLD 4.1).
func (t *Tree) count() (uint64, error) {
	size, err := t.size(t.ctx)
	if err != nil {
		return 0, fmt.Errorf("read the size of the log: %w", err)
	}
	before, now := t.seen(), state{size: size}
	err = t.ask(t.ctx, now, func(ctx context.Context, all *view) (err error) {
		if now.root, err = all.root(ctx, size); err != nil || before.root == nil {
			return err
		}
		_, err = all.growth(ctx, before, now)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("tree of %d entries after one of %d: %w", size, before.size, err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.known = now
	return size, nil
}

// Probe returns an error when nothing can be written to the volume.
func (t *Tree) Probe(ctx context.Context) error {
	return t.alone(ctx, func() error {
		file, err := t.volume.root.OpenFile(probeName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("write to the volume of the log: %w", err)
		}
		_, err = file.WriteString(time.Now().UTC().Format(time.RFC3339) + "\n")
		if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
			return fmt.Errorf("write to the volume of the log: %w", err)
		}
		return nil
	})
}

// Close ends the work in the background. Tessera does not say when its work has ended; what it still does
// then keeps the log as it is.
func (t *Tree) Close() {
	t.stop()
}

// alone runs work on the log, one after the other, and waits for it as long as the context lasts.
// The operating system can hold a file operation up for any time, and nobody can call it off; work
// that nobody waits for any more keeps its turn until it has ended.
func (t *Tree) alone(ctx context.Context, work func() error) error {
	select {
	case t.turn <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("the log is still busy: %w", context.Cause(ctx))
	}
	return await(ctx, func() error {
		defer func() { <-t.turn }()
		return work()
	})
}

// await runs work and waits for it as long as the context lasts.
func await(ctx context.Context, work func() error) error {
	ended := make(chan error, 1)
	go func() { ended <- work() }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
		return fmt.Errorf("the log does not answer: %w", context.Cause(ctx))
	}
}
