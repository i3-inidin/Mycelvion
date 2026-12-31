package tree_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/transparency-dev/tessera/api/layout"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

func TestOneProcessWorksWithTheVolume(t *testing.T) {
	directory := treetest.Volume(t)
	volume := mount(t, directory)
	if _, err := tree.Mount(directory); !errors.Is(err, tree.ErrInUse) {
		t.Fatalf("mounted twice: %v", err)
	}
	if err := volume.Close(); err != nil {
		t.Fatal(err)
	}
	mount(t, directory)
}

func TestTheLastEpochWithAnEntryTakesEntries(t *testing.T) {
	directory := treetest.Volume(t)
	volume := mount(t, directory)
	latest := func(expected uint64) {
		t.Helper()
		found, err := volume.Latest(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer found.Close()
		if found.Epoch() != expected {
			t.Errorf("epoch %d, expected %d", found.Epoch(), expected)
		}
	}
	latest(1) // a new volume
	fill(t, open(t, volume, 1), 0, 3)
	open(t, volume, 2) // it has no entry, so it has not begun
	latest(1)
	fill(t, open(t, volume, 2), 0, 1)
	latest(2)
	fill(t, open(t, volume, 10), 0, 1)
	for _, name := range []string{"epoch-011", "epoch-12a", "epoch-", "aside"} {
		if err := os.Mkdir(filepath.Join(directory, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	latest(10)
}

func TestWhatIsLeftOfAnEpochStaysReadable(t *testing.T) {
	const count = 600
	directory := treetest.Volume(t)
	volume := mount(t, directory)
	fill(t, open(t, volume, 1), 0, count)
	expected := reference{entries: contents(0, count), known: map[[2]uint64][]byte{}}
	left, err := volume.Ended(1, count, entry.Hash(expected.root(0, count)))
	if err != nil {
		t.Fatal(err)
	}
	compare(t, left, expected, [3]uint64{count, 300, count - 1})
	compare(t, left, expected, [3]uint64{300, 5, 17})
	part := chain.Section{First: 250, Count: 20}
	read, err := left.Read(t.Context(), part)
	if err != nil {
		t.Fatal(err)
	}
	for index, content := range contents(part.First, len(read)) {
		if string(read[index]) != string(content) {
			t.Errorf("entry %s instead of %s", read[index], content)
		}
	}
	change(t, directory, layout.EntriesPath(0, 0), flip)
	whole := chain.Section{First: 0, Count: count}
	if _, err := left.Read(t.Context(), whole); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("an entry that was changed: %v", err)
	}
}

func TestWhatIsLeftIsTheTreeThatTheNextEpochNames(t *testing.T) {
	volume := mount(t, treetest.Volume(t))
	log := open(t, volume, 1)
	fill(t, log, 0, 3)
	if found := size(t, log); found != 3 {
		t.Fatalf("%d entries", found)
	}
	root, err := log.Root(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		epoch, size uint64
		root        wire.Hash
		holds       bool
	}{
		"the tree of its end": {1, 3, root, true},
		"another root":        {1, 3, entry.Empty, false},
		"fewer entries":       {1, 2, root, false},
		"more entries":        {1, 4, root, false},
		"no such epoch":       {7, 3, root, false},
		"nothing is left":     {7, 0, entry.Empty, true},
	} {
		left, err := volume.Ended(test.epoch, test.size, test.root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := left.Root(t.Context(), test.size); (err == nil) != test.holds ||
			(err != nil && !errors.Is(err, chain.ErrContradiction)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := volume.Ended(1, 3, "no hash"); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("a root that is no hash: %v", err)
	}
}
