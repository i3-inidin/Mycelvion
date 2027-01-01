// How the signing goes on after a halt has locked the key of the last checkpoint (K13 LLD 4.1). Whoever stole the key
// can have signed that checkpoint as well. So the tree has to contain it like every other one, and K18 has to say that
// it has made its signatures; only then the new key signs what follows.

package checkpoints

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// lookBack reads the locked keys, after the published ones: a key that is locked between the two is in both lists then,
// and never in neither.
func (s *Signer) lookBack(ctx context.Context) error {
	if _, err := s.ports.Keys.Published(ctx, s.since); err != nil {
		return err
	}
	locked, err := s.ports.Keys.LockedKeys(ctx)
	if err != nil {
		return fmt.Errorf("read the locked keys: %w", err)
	}
	s.locked = locked
	return nil
}

// leave proves that a tree goes on from the last checkpoint, so that it can be signed. If a key of that one is locked,
// it returns the change of the key, still without the new ones.
func (s *Signer) leave(ctx context.Context, published jose.KeySet, last Signed, tree Tree) ([]KeyChange, error) {
	opened, err := s.check(published, last)
	if err != nil {
		return nil, err
	}
	if err := s.contains(ctx, last.Tree, tree); err != nil {
		return nil, err
	}
	// Somebody else has signed since this process did, or the register says so. That does not replace what this
	// process knows.
	if s.proven.Epoch == last.Epoch && s.proven.Tree != last.Tree {
		if err := s.contains(ctx, s.proven.Tree, tree); err != nil {
			return nil, err
		}
	}
	var changes []KeyChange
	if len(opened.Locked) > 0 {
		change, err := s.confirm(ctx, last.Tree, opened)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	s.trust(last)
	return changes, nil
}

// confirm asks K18 whether it has signed a checkpoint, and returns what the evidence chain gets to know about the
// change of the key.
func (s *Signer) confirm(ctx context.Context, last Tree, opened checkpoint.Opened) (KeyChange, error) {
	confirmed, err := opened.Confirm(ctx, s.ports.Keys)
	if errors.Is(err, jose.ErrUnconfirmed) {
		return KeyChange{}, fmt.Errorf("%w: %w", ErrUnconfirmed, err)
	}
	if err != nil {
		return KeyChange{}, err
	}
	change := KeyChange{
		Epoch: last.Epoch, Size: last.Size, Root: last.Root, Signed: wire.At(confirmed.At),
		Instance: confirmed.Instance, Sequence: confirmed.Sequence, Hash: wire.Hash(confirmed.Hash),
	}
	for _, key := range opened.Locked {
		if key.At.IsZero() {
			return KeyChange{}, fmt.Errorf("K18 is still locking the key %.120q of the last checkpoint", key.KeyID)
		}
		change.Locked = append(change.Locked, key.KeyID)
		if key.At.After(change.LockedAt.Time) {
			change.LockedAt = wire.At(key.At)
		}
	}
	return change, nil
}

// namesOf returns the references of keys.
func namesOf(keys []jose.PublicKey) []string {
	names := make([]string, len(keys))
	for index, key := range keys {
		names[index] = key.KeyID
	}
	return names
}

// isSame reports whether two keys are the same, whatever they are called.
func isSame(one, other jose.PublicKey) bool { return one.Thumbprint() == other.Thumbprint() }
