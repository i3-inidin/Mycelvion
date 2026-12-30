// Package tree keeps the log of an epoch as files on a volume: the entries, the Merkle tree over them
// and the size of both (K13 LLD 1 and 6). Tessera writes the files in the layout of C2SP tlog-tiles.
package tree

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/transparency-dev/tessera"
	"github.com/transparency-dev/tessera/client"
	"github.com/transparency-dev/tessera/storage/posix"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

const (
	// lockName and probeName are files beside the epochs.
	lockName  = "lock"
	probeName = "probe"
	// never is an interval that no process sees the end of.
	never = 365 * 24 * time.Hour
)

// ErrInUse is returned when another process writes the log.
var ErrInUse = errors.New("another process writes the log")

// Tree is the log of one epoch.
type Tree struct {
	volume *os.Root
	lock   *os.File
	// path is the directory of the epoch.
	path  string
	files client.FileFetcher
	size  func(ctx context.Context) (uint64, error)

	// ctx ends the work of Tessera in the background.
	ctx  context.Context
	stop context.CancelFunc
	// turn is taken by work on the log until it has really ended.
	turn chan struct{}

	mu sync.RWMutex
	// known is the tree as it was last seen; its root is nil before the first time.
	known state
}

// Open opens the log of an epoch below a directory and creates it when there is none. The directory
// belongs to one process at a time; Close gives it back.
func Open(directory string, epoch int) (*Tree, error) {
	volume, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("open the volume of the log: %w", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	opened := &Tree{volume: volume, ctx: ctx, stop: stop, turn: make(chan struct{}, 1)}
	if err := opened.open(directory, fmt.Sprintf("epoch-%d", epoch)); err != nil {
		return nil, errors.Join(err, opened.Close())
	}
	return opened, nil
}

// open locks the volume and prepares the directory of the epoch.
func (t *Tree) open(directory, epoch string) error {
	lock, err := t.volume.OpenFile(lockName, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("lock the log: %w", err)
	}
	t.lock = lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("%w: %w", ErrInUse, err)
	}
	if err := t.volume.Mkdir(epoch, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("create the log: %w", err)
	}
	if err := t.sync("."); err != nil {
		return err
	}
	if err := t.complete(epoch); err != nil {
		return err
	}
	t.path = filepath.Join(directory, epoch)
	t.files = client.FileFetcher{Root: t.path}
	// This appender never gets an entry. It removes files that a grown tree no longer needs, and for
	// that notes the size in a file called checkpoint, which is no checkpoint of K13 (unsigned).
	_, reader, err := t.appender(t.ctx, tessera.NewAppendOptions().
		WithCheckpointSigner(unsigned{}).WithCheckpointRepublishInterval(0))
	if err != nil {
		return err
	}
	t.size = reader.IntegratedSize
	return nil
}

// complete refuses a log that has entries but not their number. Tessera would take it for a new one
// and overwrite the entries.
func (t *Tree) complete(epoch string) error {
	_, entries := t.volume.Stat(epoch + "/tile")
	_, size := t.volume.Stat(epoch + "/.state/treeState")
	if entries == nil && errors.Is(size, fs.ErrNotExist) {
		return fmt.Errorf("the log has entries, but not their number: %w", chain.ErrContradiction)
	}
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
	driver, err := posix.New(ctx, posix.Config{Path: t.path})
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

// seen returns the tree as it was last seen.
func (t *Tree) seen() state {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.known
}

// Probe returns an error when nothing can be written to the volume.
func (t *Tree) Probe(ctx context.Context) error {
	return t.alone(ctx, func() error {
		file, err := t.volume.OpenFile(probeName, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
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

// Close ends the work in the background and gives the volume back. Tessera does not say when its work
// has ended; what it still does then keeps the log as it is.
func (t *Tree) Close() error {
	t.stop()
	var unlocked error
	if t.lock != nil {
		unlocked = t.lock.Close()
	}
	return errors.Join(unlocked, t.volume.Close())
}

// sync makes a change to a directory durable.
func (t *Tree) sync(name string) error {
	directory, err := t.volume.Open(name)
	if err != nil {
		return fmt.Errorf("open %s: %w", name, err)
	}
	if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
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
