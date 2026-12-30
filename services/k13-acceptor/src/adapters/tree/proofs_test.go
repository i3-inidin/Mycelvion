package tree_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/tessera/api/layout"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/adapters/tree/treetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

var hasher = rfc6962.DefaultHasher

// reference computes roots by their definition (RFC 9162, 2.1.1), without tiles.
type reference struct {
	entries [][]byte
	known   map[[2]uint64][]byte
}

// root returns the root of the entries from begin on and before end; there is at least one.
func (r reference) root(begin, end uint64) []byte {
	part := [2]uint64{begin, end}
	if found := r.known[part]; found != nil {
		return found
	}
	if end-begin == 1 {
		return hasher.HashLeaf(r.entries[begin])
	}
	split := uint64(1)
	for split*2 < end-begin {
		split *= 2
	}
	r.known[part] = hasher.HashChildren(r.root(begin, begin+split), r.root(begin+split, end))
	return r.known[part]
}

// raw returns hashes as the library for proofs takes them.
func raw(t *testing.T, hashes []wire.Hash) [][]byte {
	t.Helper()
	found := make([][]byte, len(hashes))
	for index, each := range hashes {
		var err error
		if found[index], err = each.Bytes(); err != nil {
			t.Fatal(err)
		}
	}
	return found
}

func TestRootsAndProofsHoldForEveryTreeThereWas(t *testing.T) {
	for name, rounds := range map[string][]int{
		"small":        {1, 1, 5, 247, 1, 2, 300, 211},
		"three levels": {65_000, 600, 900},
	} {
		t.Run(name, func(t *testing.T) {
			log := open(t, treetest.Volume(t))
			expected, size := reference{known: map[[2]uint64][]byte{}}, uint64(0)
			for _, count := range rounds {
				expected.entries = append(expected.entries, contents(size, count)...)
				size = fill(t, log, size, count)
			}
			random := rand.New(rand.NewPCG(1, size)) //nolint:gosec // a test that can be repeated, no secret
			compare(t, log, expected, [3]uint64{size, size, size - 1})
			for range 100 {
				of := 1 + random.Uint64N(size)
				compare(t, log, expected, [3]uint64{of, 1 + random.Uint64N(of), random.Uint64N(of)})
			}
		})
	}
}

// compare checks root and proofs of an earlier tree: its size, that of a tree before it, and an entry.
func compare(t *testing.T, log *tree.Tree, expected reference, at [3]uint64) {
	t.Helper()
	of, from, sequence := at[0], at[1], at[2]
	wanted := expected.root(0, of)
	if root, err := log.Root(t.Context(), of); err != nil || root != entry.Hash(wanted) {
		t.Errorf("root of %d entries: %s, %v", of, root, err)
	}
	included, err := log.Inclusion(t.Context(), sequence, of)
	if err != nil {
		t.Fatal(err)
	}
	leaf := hasher.HashLeaf(expected.entries[sequence])
	if err := proof.VerifyInclusion(hasher, sequence, of, leaf, raw(t, included), wanted); err != nil {
		t.Errorf("entry %d in %d: %v", sequence, of, err)
	}
	grown, err := log.Consistency(t.Context(), from, of)
	if err != nil {
		t.Fatal(err)
	}
	if err := proof.VerifyConsistency(hasher, from, of, raw(t, grown), expected.root(0, from), wanted); err != nil {
		t.Errorf("from %d to %d: %v", from, of, err)
	}
}

func TestTheRootWithoutEntriesIsThatOfTheEmptyTree(t *testing.T) {
	log := open(t, treetest.Volume(t))
	if found := size(t, log); found != 0 {
		t.Errorf("%d entries", found)
	}
	if root, err := log.Root(t.Context(), 0); err != nil || root != entry.Empty {
		t.Errorf("root %s, %v", root, err)
	}
}

// A proof that does not hold would accuse the log of whoever asks. K13 has to notice it first.
func TestNoProofIsMadeFromChangedTiles(t *testing.T) {
	const size = 600
	leaves, inner := layout.TilePath(0, 0, 0), layout.TilePath(1, 0, layout.PartialTileSize(1, 0, size))
	half := func(content []byte) []byte { return content[:len(content)/2] }
	for name, test := range map[string]struct {
		name string
		edit func([]byte) []byte
	}{
		"leaf changed":       {leaves, flip},
		"leaves cut":         {leaves, half},
		"leaves lost":        {leaves, nil},
		"inner hash changed": {inner, flip},
		"inner hashes cut":   {inner, half},
		"inner hashes lost":  {inner, nil},
	} {
		t.Run(name, func(t *testing.T) {
			directory := treetest.Volume(t)
			log := open(t, directory)
			fill(t, log, 0, size)
			change(t, directory, test.name, test.edit)
			if _, err := log.Inclusion(t.Context(), 5, size); !errors.Is(err, chain.ErrContradiction) {
				t.Errorf("inclusion: %v", err)
			}
			if _, err := log.Consistency(t.Context(), 5, size); !errors.Is(err, chain.ErrContradiction) {
				t.Errorf("consistency: %v", err)
			}
		})
	}
}
