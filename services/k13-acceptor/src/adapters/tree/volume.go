// The volume of the logs (K13 LLD 6 and 6.1). It has a directory for each epoch, and one process at a time works
// with it.

package tree

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/transparency-dev/tessera/client"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

const (
	// lockName and probeName are files beside the directories of the epochs, whose names begin with prefix.
	lockName  = "lock"
	probeName = "probe"
	prefix    = "epoch-"
	// first is the epoch of a new installation.
	first = 1
)

// ErrInUse is returned when another process works with the volume.
var ErrInUse = errors.New("another process writes the log")

// Volume is the directory with the logs of all epochs.
type Volume struct {
	directory string
	root      *os.Root
	lock      *os.File
	// ctx ends what Tessera does in the background, in all logs.
	ctx  context.Context
	stop context.CancelFunc
}

// Mount takes a directory for this process alone; Close gives it back.
func Mount(directory string) (*Volume, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, fmt.Errorf("open the volume of the log: %w", err)
	}
	mounted := &Volume{directory: directory, root: root}
	mounted.ctx, mounted.stop = context.WithCancel(context.Background())
	if err := mounted.take(); err != nil {
		return nil, errors.Join(err, mounted.Close())
	}
	return mounted, nil
}

// take locks the volume.
func (v *Volume) take() error {
	lock, err := v.root.OpenFile(lockName, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("lock the log: %w", err)
	}
	v.lock = lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("%w: %w", ErrInUse, err)
	}
	return nil
}

// Close ends the work in the background and gives the volume back. Tessera does not say when its work has ended;
// what it still does then keeps the logs as they are.
func (v *Volume) Close() error {
	v.stop()
	var unlocked error
	if v.lock != nil {
		unlocked = v.lock.Close()
	}
	return errors.Join(unlocked, v.root.Close())
}

// Latest opens the log of the last epoch, which is the first one on a new volume. A later epoch without an entry
// has not begun. One that cannot say how many entries it has counts as the last one: whoever asks it for its size
// gets the error.
func (v *Volume) Latest(ctx context.Context) (*Tree, error) {
	numbers, err := v.epochs()
	if err != nil {
		return nil, err
	}
	for _, number := range slices.Backward(numbers) {
		opened, err := v.Open(number)
		if err != nil {
			return nil, err
		}
		if size, err := opened.size(ctx); err != nil || size > 0 {
			return opened, nil
		}
		opened.Close()
	}
	return v.Open(first)
}

// epochs returns the numbers of the later epochs that have a directory, in order.
func (v *Volume) epochs() ([]uint64, error) {
	found, err := fs.ReadDir(v.root.FS(), ".")
	if err != nil {
		return nil, fmt.Errorf("read the volume of the log: %w", err)
	}
	var numbers []uint64
	for _, each := range found {
		number, err := strconv.ParseUint(strings.TrimPrefix(each.Name(), prefix), 10, 31)
		if err == nil && number > first && each.Name() == nameOf(number) {
			numbers = append(numbers, number)
		}
	}
	slices.Sort(numbers)
	return numbers, nil
}

// nameOf returns the name of the directory of an epoch.
func nameOf(epoch uint64) string {
	return prefix + strconv.FormatUint(epoch, 10)
}

// Open opens the log of an epoch that takes entries, and creates it when there is none.
func (v *Volume) Open(epoch uint64) (*Tree, error) {
	name := nameOf(epoch)
	if err := v.root.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("create the log: %w", err)
	}
	if err := v.sync("."); err != nil {
		return nil, err
	}
	if err := v.complete(name); err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(v.ctx)
	opened := &Tree{epoch: epoch, volume: v, ctx: ctx, stop: stop, turn: make(chan struct{}, 1)}
	opened.files = client.FileFetcher{Root: filepath.Join(v.directory, name)}
	if err := opened.start(); err != nil {
		stop()
		return nil, err
	}
	return opened, nil
}

// sync makes a change to a directory durable.
func (v *Volume) sync(name string) error {
	directory, err := v.root.Open(name)
	if err != nil {
		return fmt.Errorf("open %s: %w", name, err)
	}
	if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// complete refuses a log that has entries but not their number. Tessera would take it for a new one
// and overwrite the entries.
func (v *Volume) complete(epoch string) error {
	_, entries := v.root.Stat(epoch + "/tile")
	_, size := v.root.Stat(epoch + "/.state/treeState")
	if entries == nil && errors.Is(size, fs.ErrNotExist) {
		return fmt.Errorf("the log has entries, but not their number: %w", chain.ErrContradiction)
	}
	return nil
}

// Ended returns the log of an epoch that has ended, by the size and the root of the tree that is left. Nothing
// is written there any more.
func (v *Volume) Ended(epoch, size uint64, root wire.Hash) (*Log, error) {
	raw, err := root.Bytes()
	if err != nil {
		return nil, fmt.Errorf("root of epoch %d: %w: %w", epoch, chain.ErrContradiction, err)
	}
	files := client.FileFetcher{Root: filepath.Join(v.directory, nameOf(epoch))}
	return &Log{files: files, known: state{size, raw}}, nil
}
