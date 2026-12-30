// What a checkpoint proves about entries and about the checkpoints before it (RFC 9162, 2.1.3 and 2.1.4).

package checkpoint

import (
	"errors"
	"fmt"

	"github.com/transparency-dev/merkle/proof"
	"github.com/transparency-dev/merkle/rfc6962"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ErrProof is wrapped by every error about a proof that does not hold.
var ErrProof = errors.New("proof does not hold")

// Contains checks with a consistency proof that the tree begins with the tree of an earlier checkpoint:
// nothing that was in that one is changed or gone.
func (c Checkpoint) Contains(earlier Checkpoint, consistency []wire.Hash) error {
	if c.Origin != earlier.Origin {
		return fmt.Errorf("%w: it is about two trees, %.200q and %.200q", ErrProof, earlier.Origin, c.Origin)
	}
	hashes, err := raw(append([]wire.Hash{earlier.Root, c.Root}, consistency...))
	if err != nil {
		return err
	}
	before, after := hashes[0], hashes[1]
	return result(proof.VerifyConsistency(rfc6962.DefaultHasher, earlier.Size, c.Size, hashes[2:], before, after))
}

// Includes checks with an inclusion proof that an entry with this leaf stands at its place in the tree.
func (c Checkpoint) Includes(sequence uint64, leaf wire.Hash, inclusion []wire.Hash) error {
	hashes, err := raw(append([]wire.Hash{leaf, c.Root}, inclusion...))
	if err != nil {
		return err
	}
	entry, root := hashes[0], hashes[1]
	return result(proof.VerifyInclusion(rfc6962.DefaultHasher, sequence, c.Size, entry, hashes[2:], root))
}

// raw returns the bytes of SHA-256 hashes.
func raw(hashes []wire.Hash) ([][]byte, error) {
	values := make([][]byte, len(hashes))
	for index, hash := range hashes {
		value, err := bytesOf(hash)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrProof, err)
		}
		values[index] = value
	}
	return values, nil
}

// result says in one sentence why a proof does not hold. The module prints both roots as numbers.
func result(err error) error {
	if err == nil {
		return nil
	}
	if _, mismatch := errors.AsType[proof.RootMismatchError](err); mismatch {
		return fmt.Errorf("%w: it leads to another root", ErrProof)
	}
	return fmt.Errorf("%w: %w", ErrProof, err)
}
