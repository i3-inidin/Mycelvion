// One look at the tree: what it is compared with, and when it is signed.

package checkpoints

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// rest is how long a tree that has grown waits after the last checkpoint. It is over a moment before
	// the look that comes one minute after it.
	rest = time.Minute - pause/2
	// enough is the number of new entries that do not wait (K13 LLD 4.1).
	enough = 10_000
)

// sign signs the tree if it has grown and its time has come. Without an error there is nothing left to do.
func (s *Signer) sign(ctx context.Context) error {
	if err := s.recall(ctx); err != nil {
		return err
	}
	last, err := s.latest(ctx)
	if err != nil {
		return err
	}
	tree, err := s.ports.Log.Tree(ctx)
	if err != nil {
		return err
	}
	if err := last.contradicts(tree); err != nil {
		return err
	}
	if err := s.trace(ctx, tree); err != nil {
		return err
	}
	if tree.Size == last.Size || (tree.Size-last.Size < enough && s.canWait(last)) {
		return nil
	}
	return s.follow(ctx, last, tree)
}

// follow signs a tree after a proof that it contains the last one that was signed.
func (s *Signer) follow(ctx context.Context, last Signed, tree Tree) error {
	published, err := s.ports.Keys.Published(ctx)
	if err != nil {
		return err
	}
	if last.Size > 0 {
		err = s.compare(ctx, published, last, tree)
	} else if tree.Size >= enough {
		s.log.Warn("there is no checkpoint yet although the tree is not new", "entries", tree.Size)
	}
	if err != nil {
		return err
	}
	note, keys, err := checkpoint.Sign(ctx, s.ports.Keys, published, s.describe(tree))
	if err != nil {
		return err
	}
	return s.add(ctx, last.Tree, Signed{Tree: tree, Note: note, Created: wire.Now(), Keys: keys})
}

// latest returns the last checkpoint; its size is zero if there is none. A register that has lost it, e.g.
// with a server that took over too early, gets it back: this process still has it, and the next tree must
// not be compared with an older one.
func (s *Signer) latest(ctx context.Context) (Signed, error) {
	last, err := s.ports.Register.Latest(ctx)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Signed{}, err
	}
	if s.proven.after(last) {
		s.log.Error("the register has lost the last checkpoint and gets it back", "entries", s.proven.Size)
		if err := s.ports.Register.Add(ctx, last.Tree, s.proven); err != nil {
			return Signed{}, err
		}
		last = s.proven
	}
	s.keep(last)
	return last, nil
}

// trust remembers a checkpoint whose signatures this process has made or checked, if it is the last one.
func (s *Signer) trust(signed Signed) {
	if signed.after(s.proven) {
		s.proven = signed
	}
}

// after reports whether a checkpoint is newer than another one.
func (last Signed) after(other Signed) bool {
	return last.Epoch > other.Epoch || (last.Epoch == other.Epoch && last.Size > other.Size)
}

// describe returns what a checkpoint says about a tree.
func (s *Signer) describe(tree Tree) checkpoint.Checkpoint {
	return checkpoint.Checkpoint{
		Origin: checkpoint.Origin(s.installation, tree.Epoch), Size: tree.Size, Root: tree.Root,
	}
}

// canWait reports whether a tree that has grown need not be signed yet, because the last checkpoint is new,
// whoever signed it. After a contradiction only a comparison shows that it is over, so that one is due at
// once; so is one when the last checkpoint seems to lie ahead, because the clock was set back.
func (s *Signer) canWait(last Signed) bool {
	state, _ := s.Report()
	age := time.Since(last.Created.Time)
	return state != Halted && age >= 0 && age < rest
}

// contradicts returns what can be said against a tree without a proof.
func (last Signed) contradicts(tree Tree) error {
	switch {
	case last.Size == 0:
		return nil
	case tree.Epoch != last.Epoch:
		return fmt.Errorf("%w: it is that of epoch %d, not %d", ErrContradiction, tree.Epoch, last.Epoch)
	case tree.Size < last.Size:
		return fmt.Errorf("%w: it has %d entries, not %d", ErrContradiction, tree.Size, last.Size)
	case tree.Size == last.Size && tree.Root != last.Root:
		return fmt.Errorf("%w: with the same %d entries it has another root", ErrContradiction, tree.Size)
	}
	return nil
}

// compare proves that a tree contains one that was signed. Whoever can change the register could change what
// is compared, so its note needs both signatures by keys that K18 publishes.
func (s *Signer) compare(ctx context.Context, published jose.KeySet, last Signed, tree Tree) error {
	keys := make([]jose.PublicKey, 0, len(last.Keys))
	for _, key := range last.Keys {
		known, found := published.Find(key.KeyID)
		if !found {
			return fmt.Errorf("the key %.120q of a checkpoint is not published by K18", key.KeyID)
		}
		keys = append(keys, known)
	}
	next := s.describe(tree)
	earlier, err := checkpoint.Open(last.Note, next.Origin, keys...)
	if err != nil {
		return fmt.Errorf("%w: its note was changed: %w", ErrContradiction, err)
	}
	if earlier.Size != last.Size || earlier.Root != last.Root {
		return fmt.Errorf("%w: its note is about another tree", ErrContradiction)
	}
	s.trust(last)
	var proof []wire.Hash
	if earlier.Size < next.Size {
		if proof, err = s.ports.Log.Consistency(ctx, earlier.Size, next.Size); err != nil {
			return err
		}
	}
	if err := next.Contains(earlier, proof); err != nil {
		return fmt.Errorf("%w: %w", ErrContradiction, err)
	}
	return nil
}

// add keeps a new checkpoint and tells the others. When two processes sign at the same moment, that of the
// slower one is dropped, and its next look goes on from the other's.
func (s *Signer) add(ctx context.Context, after Tree, signed Signed) error {
	err := s.ports.Register.Add(ctx, after, signed)
	if errors.Is(err, ErrOvertaken) {
		return nil
	}
	if err != nil {
		return err
	}
	s.trust(signed)
	s.keep(signed)
	s.log.Info("checkpoint signed", "entries", signed.Size)
	s.send(ctx, "k13.checkpoint.created", struct {
		Epoch uint64    `json:"epoch"`
		Size  uint64    `json:"size"`
		Root  wire.Hash `json:"root"`
	}(signed.Tree))
	return nil
}

// keep remembers the last checkpoint for those who ask how the signing goes.
func (s *Signer) keep(last Signed) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = last
}
