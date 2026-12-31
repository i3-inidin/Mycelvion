package tree_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/transparency-dev/tessera/api/layout"

	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// mount takes a directory as the volume of the log until the test ends.
func mount(t *testing.T, directory string) *tree.Volume {
	t.Helper()
	volume, err := tree.Mount(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = volume.Close() })
	return volume
}

// open opens the log of an epoch until the test ends.
func open(t *testing.T, on *tree.Volume, epoch uint64) *tree.Tree {
	t.Helper()
	opened, err := on.Open(epoch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(opened.Close)
	return opened
}

// first opens the log of the first epoch in a directory until the test ends.
func first(t *testing.T, directory string) *tree.Tree {
	t.Helper()
	return open(t, mount(t, directory), 1)
}

// contents returns entries with different texts for places from first on.
func contents(first uint64, count int) [][]byte {
	made := make([][]byte, count)
	place := first
	for index := range made {
		made[index] = fmt.Appendf(nil, `{"entry":%d}`, place)
		place++
	}
	return made
}

// fill appends entries to a log that has first of them and returns how many it has then.
func fill(t *testing.T, to *tree.Tree, first uint64, count int) uint64 {
	t.Helper()
	added := contents(first, count)
	if err := to.Append(t.Context(), first, added); err != nil {
		t.Fatal(err)
	}
	return first + uint64(len(added))
}

// size returns the number of entries.
func size(t *testing.T, of *tree.Tree) uint64 {
	t.Helper()
	found, err := of.Size(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// file returns the path of a file of the log.
func file(directory, name string) string {
	return filepath.Join(directory, "epoch-1", name)
}

func TestRoundsOfAnySizeKeepTheirOrder(t *testing.T) {
	volume := mount(t, treetest.Volume(t))
	log := open(t, volume, 1)
	var expected uint64
	for _, count := range []int{1, 254, 1, 1, 256, 999, 2} {
		expected = fill(t, log, expected, count)
		if found := size(t, log); found != expected {
			t.Fatalf("%d entries, expected %d", found, expected)
		}
	}
	log.Close()
	log = open(t, volume, 1)
	if found := size(t, log); found != expected {
		t.Fatalf("%d entries after opening again, expected %d", found, expected)
	}
	for _, part := range []chain.Section{
		{First: 0, Count: 1}, {First: 200, Count: 600}, {First: expected - 1, Count: 1}, {First: 0, Count: expected},
	} {
		read, err := log.Read(t.Context(), part)
		if err != nil {
			t.Fatal(err)
		}
		wanted := contents(part.First, len(read))
		if uint64(len(read)) != part.Count || !bytes.Equal(bytes.Join(read, nil), bytes.Join(wanted, nil)) {
			t.Errorf("section %v has other entries", part)
		}
	}
}

func TestEntriesForAnotherPlaceAreNotWritten(t *testing.T) {
	log := first(t, treetest.Volume(t))
	fill(t, log, 0, 3)
	for _, place := range []uint64{2, 4} {
		if err := log.Append(t.Context(), place, contents(place, 1)); !errors.Is(err, chain.ErrContradiction) {
			t.Errorf("place %d: %v", place, err)
		}
	}
	if found := size(t, log); found != 3 {
		t.Errorf("%d entries", found)
	}
}

// flip changes one bit in the middle of a file.
func flip(content []byte) []byte {
	content[len(content)/2] ^= 1
	return content
}

func TestChangesOnTheVolumeAreFound(t *testing.T) {
	bundle, leaves := layout.EntriesPath(0, 0), layout.TilePath(0, 0, 0)
	for name, test := range map[string]struct {
		name string
		edit func([]byte) []byte
	}{
		"entry changed":   {bundle, flip},
		"leaf changed":    {leaves, flip},
		"entries cut":     {bundle, func(content []byte) []byte { return content[:len(content)/2] }},
		"entries emptied": {bundle, func([]byte) []byte { return nil }},
		"entries lost":    {bundle, nil},
		"leaves lost":     {leaves, nil},
	} {
		t.Run(name, func(t *testing.T) {
			directory := treetest.Volume(t)
			log := first(t, directory)
			fill(t, log, 0, 300)
			change(t, directory, test.name, test.edit)
			_, err := log.Read(t.Context(), chain.Section{First: 0, Count: 256})
			if !errors.Is(err, chain.ErrContradiction) {
				t.Errorf("reading the bundle: %v", err)
			}
			if _, err := log.Read(t.Context(), chain.Section{First: 256, Count: 44}); err != nil {
				t.Errorf("reading the next bundle: %v", err)
			}
		})
	}
}

// Whoever changes an entry can change its leaf as well. Then it no longer fits the hashes above.
func TestAnEntryChangedTogetherWithItsLeafIsFound(t *testing.T) {
	directory := treetest.Volume(t)
	log := first(t, directory)
	fill(t, log, 0, 300)
	change(t, directory, layout.EntriesPath(0, 0), func(content []byte) []byte {
		return bytes.Replace(content, []byte(`{"entry":7}`), []byte(`{"entry":8}`), 1)
	})
	change(t, directory, layout.TilePath(0, 0, 0), func(content []byte) []byte {
		return slices.Replace(content, 7*sha256.Size, 8*sha256.Size, hasher.HashLeaf([]byte(`{"entry":8}`))...)
	})
	for _, part := range []chain.Section{{First: 7, Count: 1}, {First: 200, Count: 1}} {
		if _, err := log.Read(t.Context(), part); !errors.Is(err, chain.ErrContradiction) {
			t.Errorf("reading entry %d: %v", part.First, err)
		}
	}
}

func TestATreeThatWasChangedDoesNotGrow(t *testing.T) {
	directory := treetest.Volume(t)
	log := first(t, directory)
	fill(t, log, 0, 600)
	inner := layout.TilePath(1, 0, layout.PartialTileSize(1, 0, 600))
	change(t, directory, inner, flip)
	if err := log.Append(t.Context(), 600, contents(600, 1)); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("the entry after the change: %v", err)
	}
	if _, err := log.Size(t.Context()); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("the size after the change: %v", err)
	}
}

// change edits a file of the log, or removes it when there is no edit.
func change(t *testing.T, directory, name string, edit func([]byte) []byte) {
	t.Helper()
	content, err := fs.ReadFile(os.DirFS(directory), "epoch-1/"+name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file(directory, name)); err != nil {
		t.Fatal(err)
	}
	if edit == nil {
		return
	}
	if err := os.WriteFile(file(directory, name), edit(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestALogWithoutItsSizeIsNotTakenForANewOne(t *testing.T) {
	directory := treetest.Volume(t)
	volume := mount(t, directory)
	log := open(t, volume, 1)
	fill(t, log, 0, 3)
	log.Close()
	if err := os.RemoveAll(file(directory, ".state")); err != nil {
		t.Fatal(err)
	}
	if _, err := volume.Open(1); !errors.Is(err, chain.ErrContradiction) {
		t.Errorf("error %v", err)
	}
}

// A volume that no longer takes files must not end the process, and what was not written must not
// count.
func TestAFailureToWriteIsAnErrorAndPasses(t *testing.T) {
	for name, path := range map[string]string{"entries": "tile", "lock": ".state/treeState.lock"} {
		t.Run(name, func(t *testing.T) {
			directory := treetest.Volume(t)
			log := first(t, directory)
			fill(t, log, 0, 2)
			original, aside := file(directory, path), filepath.Join(directory, "aside")
			if err := os.Rename(original, aside); err != nil {
				t.Fatal(err)
			}
			obstruct(t, original, aside)
			err := log.Append(t.Context(), 2, contents(2, 2))
			if err == nil || errors.Is(err, chain.ErrContradiction) {
				t.Errorf("error %v", err)
			}
			if err := errors.Join(os.RemoveAll(original), os.Rename(aside, original)); err != nil {
				t.Fatal(err)
			}
			if found := size(t, log); found != 2 {
				t.Errorf("%d entries", found)
			}
			fill(t, log, 2, 2)
		})
	}
}

// obstruct puts a directory where a file was, or a file where a directory was.
func obstruct(t *testing.T, path, was string) {
	t.Helper()
	before, err := os.Stat(was)
	if err != nil {
		t.Fatal(err)
	}
	if before.IsDir() {
		err = os.WriteFile(path, nil, 0o600)
	} else {
		err = os.Mkdir(path, 0o700)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheProbeNoticesAVolumeThatTakesNothing(t *testing.T) {
	directory := treetest.Volume(t)
	log := first(t, directory)
	if err := log.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(directory, "probe")
	if err := errors.Join(os.Remove(probe), os.Mkdir(probe, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := log.Probe(t.Context()); err == nil {
		t.Error("the probe wrote to a directory")
	}
}
