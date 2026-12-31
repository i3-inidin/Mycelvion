package checkpoint_test

import (
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/checkpointtest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// grown returns a tree with a number of entries.
func grown(size int) *testonly.Tree {
	made := testonly.New(rfc6962.DefaultHasher)
	for index := range size {
		made.AppendData([]byte(strconv.Itoa(index)))
	}
	return made
}

// hashes returns raw hashes in the form of the contracts.
func hashes(raw ...[]byte) []wire.Hash {
	made := make([]wire.Hash, len(raw))
	for index, value := range raw {
		made[index] = wire.Hash("sha256:" + hex.EncodeToString(value))
	}
	return made
}

// at returns the checkpoint of a tree at a size.
func at(of *testonly.Tree, size uint64) checkpoint.Checkpoint {
	return checkpoint.Checkpoint{Origin: origin, Size: size, Root: hashes(of.HashAt(size))[0]}
}

func TestEveryTreeContainsTheOnesBefore(t *testing.T) {
	made := grown(40)
	for to := range uint64(41) {
		for from := range to + 1 {
			proof, err := made.ConsistencyProof(from, to)
			if err != nil {
				t.Fatal(err)
			}
			if err := at(made, to).Contains(at(made, from), hashes(proof...)); err != nil {
				t.Errorf("%d in %d: %v", from, to, err)
			}
		}
	}
}

func TestATreeThatWasChangedDoesNotContainTheOneBefore(t *testing.T) {
	made, changed := grown(40), testonly.New(rfc6962.DefaultHasher)
	for index := range 40 {
		changed.AppendData([]byte(strconv.Itoa(index / 2)))
	}
	raw, err := changed.ConsistencyProof(17, 40)
	if err != nil {
		t.Fatal(err)
	}
	proof, elsewhere := hashes(raw...), at(changed, 17)
	elsewhere.Origin += "/epoch-2"
	backwards := slices.Clone(proof)
	slices.Reverse(backwards)
	for name, test := range map[string]struct {
		later, earlier checkpoint.Checkpoint
		proof          []wire.Hash
	}{
		"another entry":        {at(changed, 40), at(made, 17), proof},
		"a shorter tree":       {at(changed, 17), at(changed, 40), proof},
		"the same size":        {at(changed, 40), at(made, 40), nil},
		"no proof":             {at(changed, 40), at(changed, 17), nil},
		"half a proof":         {at(changed, 40), at(changed, 17), proof[1:]},
		"another order":        {at(changed, 40), at(changed, 17), backwards},
		"something else":       {at(changed, 40), at(changed, 17), []wire.Hash{"sha256:"}},
		"a tree that it isn't": {at(changed, 40), elsewhere, proof},
	} {
		if err := test.later.Contains(test.earlier, test.proof); !errors.Is(err, checkpoint.ErrProof) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestEveryEntryIsAtItsPlace(t *testing.T) {
	made := grown(40)
	for size := range uint64(41) {
		for sequence := range size {
			proof, err := made.InclusionProof(sequence, size)
			if err != nil {
				t.Fatal(err)
			}
			leaf, inclusion := hashes(made.LeafHash(sequence))[0], hashes(proof...)
			if err := at(made, size).Includes(sequence, leaf, inclusion); err != nil {
				t.Errorf("%d in %d: %v", sequence, size, err)
			}
			if err := at(made, size).Includes(sequence+1, leaf, inclusion); !errors.Is(err, checkpoint.ErrProof) {
				t.Errorf("%d in %d at another place: %v", sequence, size, err)
			}
			other := hashes(rfc6962.DefaultHasher.HashLeaf([]byte("other")))[0]
			if err := at(made, size).Includes(sequence, other, inclusion); !errors.Is(err, checkpoint.ErrProof) {
				t.Errorf("another entry at %d in %d: %v", sequence, size, err)
			}
		}
	}
}

// The tree for the tests of others proves what this package checks.
func TestATreeForOtherTestsProvesItsEntries(t *testing.T) {
	var leaves []wire.Hash
	for index := range 7 {
		leaves = append(leaves, wire.SHA256([]byte(strconv.Itoa(index))))
	}
	made := checkpointtest.Grow(t, leaves...)
	said := made.Checkpoint(origin)
	for index, leaf := range leaves {
		proof, err := made.Inclusion(uint64(index), said.Size)
		if err == nil {
			err = said.Includes(uint64(index), leaf, proof)
		}
		if err != nil {
			t.Errorf("entry %d: %v", index, err)
		}
	}
	if _, err := made.Inclusion(7, said.Size); err == nil {
		t.Error("the tree proves an entry that it does not have")
	}
}
