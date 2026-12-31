// A tree over the leaves of entries, which takes the place of the log of K13.

package checkpointtest

import (
	"encoding/hex"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Tree is a tree that can prove what it has.
type Tree struct{ grown *testonly.Tree }

// Grow returns the tree over leaves in their order.
func Grow(t *testing.T, leaves ...wire.Hash) *Tree {
	t.Helper()
	made := testonly.New(rfc6962.DefaultHasher)
	for _, leaf := range leaves {
		raw, err := leaf.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		made.Append(raw)
	}
	return &Tree{made}
}

// Checkpoint returns what a checkpoint of the whole tree says.
func (g *Tree) Checkpoint(origin string) checkpoint.Checkpoint {
	size := g.grown.Size()
	return checkpoint.Checkpoint{Origin: origin, Size: size, Root: form(g.grown.HashAt(size))}
}

// Inclusion proves that an entry was there when the tree had a size.
func (g *Tree) Inclusion(sequence, size uint64) ([]wire.Hash, error) {
	proof, err := g.grown.InclusionProof(sequence, size)
	if err != nil {
		return nil, err
	}
	made := make([]wire.Hash, len(proof))
	for index, raw := range proof {
		made[index] = form(raw)
	}
	return made, nil
}

// form returns a hash in the form of the contracts.
func form(raw []byte) wire.Hash { return wire.Hash("sha256:" + hex.EncodeToString(raw)) }
