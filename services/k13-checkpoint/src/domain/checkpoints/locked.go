// How the signing goes on after a halt has locked the key of the last checkpoint (K13 LLD 4.1). Whoever stole the key
// can have signed that checkpoint as well. So the tree has to contain it like every other one, and K18 has to say that
// it has made its signatures; only then the new key signs what follows.

package checkpoints

import (
	"context"
	"errors"
	"fmt"
	"slices"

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
	change, err := changeFrom(last, opened.Locked)
	change.Confirmed, change.Record = true, &Record{
		Signed: wire.At(confirmed.At), Instance: confirmed.Instance, Sequence: confirmed.Sequence,
		Hash: wire.Hash(confirmed.Hash),
	}
	return change, err
}

// account asks K18 about a checkpoint from which a new epoch goes on, if a key of it is locked. Two people confirm the
// epoch, so it begins also when K18 has no record of the signatures. But they have to know that, so the change of the
// key says so. When K18 does not answer, nothing begins.
func (s *Signer) account(ctx context.Context, crossing *Crossing, last Signed, opened checkpoint.Opened) error {
	isKnown := slices.ContainsFunc(crossing.Changes, func(change KeyChange) bool {
		return change.Epoch == last.Epoch && change.Size == last.Size
	})
	if len(opened.Locked) == 0 || isKnown {
		return nil
	}
	change, err := s.confirm(ctx, last.Tree, opened)
	if errors.Is(err, ErrUnconfirmed) {
		change, err = changeFrom(last.Tree, opened.Locked)
	}
	if err != nil {
		return err
	}
	crossing.Changes = append(crossing.Changes, change)
	return nil
}

// tell writes to the log from which checkpoints by a locked key the signing has gone on.
func (s *Signer) tell(changes []KeyChange) {
	for _, change := range changes {
		if change.Confirmed {
			s.log.Warn("K18 has confirmed the last checkpoint by a locked key, a new one goes on", "entries",
				change.Size)
			continue
		}
		s.log.Error("a new epoch has begun after a checkpoint by a locked key that K18 has no record of; nobody "+
			"knows whether that is genuine", "entries", change.Size)
	}
}

// changeFrom returns what is known about a checkpoint by locked keys without the journal of K18.
func changeFrom(last Tree, locked []jose.LockedKey) (KeyChange, error) {
	change := KeyChange{Epoch: last.Epoch, Size: last.Size, Root: last.Root}
	for _, key := range locked {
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

// signedBy completes changes with the keys of the checkpoint that comes next.
func signedBy(changes []KeyChange, keys []jose.PublicKey) {
	for index := range changes {
		for _, key := range keys {
			changes[index].Keys = append(changes[index].Keys, key.KeyID)
		}
	}
}

// isSame reports whether two keys are the same, whatever they are called.
func isSame(one, other jose.PublicKey) bool { return one.Thumbprint() == other.Thumbprint() }
