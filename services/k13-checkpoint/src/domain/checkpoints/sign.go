// One look at the tree: what it is compared with, and when it is signed.

package checkpoints

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// sign does what is due. When a key is missing among those that this process remembers, because K18 has replaced it
// meanwhile, everything begins again with newer ones, once. It is not enough to sign again: after an emergency
// rotation the last checkpoint is by a locked key, and the new key must not confirm what follows from it before K18
// has done that (locked.go).
func (s *Signer) sign(ctx context.Context) error {
	s.since, s.locked = time.Time{}, nil
	err := s.attempt(ctx)
	isOld := errors.Is(err, jose.ErrKeyReplaced) || errors.Is(err, jose.ErrUnknownKey)
	if !isOld || errors.Is(err, ErrContradiction) {
		return err
	}
	s.since = time.Now() // keys that were read during the failed attempt can be the same old ones
	if err := s.lookBack(ctx); err != nil {
		return err
	}
	return s.attempt(ctx)
}

// attempt signs the tree if it has grown and its time has come. Without an error there is nothing left to do.
func (s *Signer) attempt(ctx context.Context) error {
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
	isNew, err := s.isNew(ctx, last, tree)
	if err != nil {
		return err
	}
	if isNew {
		return s.cross(ctx, last, tree)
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
	published, err := s.ports.Keys.Published(ctx, s.since)
	if err != nil {
		return err
	}
	var changes []KeyChange
	if last.Size > 0 {
		changes, err = s.leave(ctx, published, last, tree)
	} else if tree.Size >= enough {
		s.log.Warn("there is no checkpoint yet although the tree is not new", "entries", tree.Size)
	}
	if err != nil {
		return err
	}
	signed, err := s.seal(ctx, published, tree)
	if err != nil {
		return err
	}
	for index := range changes {
		changes[index].Keys = namesOf(signed.Keys)
	}
	return s.add(ctx, last.Tree, signed, changes...)
}

// seal returns the checkpoint of a tree with both signatures.
func (s *Signer) seal(ctx context.Context, published jose.KeySet, tree Tree) (Signed, error) {
	note, keys, err := checkpoint.Sign(ctx, s.ports.Keys, published, s.describe(tree))
	if err != nil {
		return Signed{}, err
	}
	return Signed{Tree: tree, Note: note, Created: wire.Now(), Keys: keys}, nil
}

// find returns the last checkpoint of those that are looked at; its size is zero if there is none.
func (s *Signer) find(ctx context.Context, of Which) (Signed, error) {
	found, err := s.ports.Register.Last(ctx, of)
	if errors.Is(err, ErrNotFound) {
		return Signed{}, nil
	}
	return found, err
}

// latest returns the last checkpoint; its size is zero if there is none. A register that has lost it, e.g.
// with a server that took over too early, gets it back: this process still has it, and the next tree must
// not be compared with an older one.
func (s *Signer) latest(ctx context.Context) (Signed, error) {
	last, err := s.find(ctx, Which{})
	if err != nil {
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

// trust remembers a checkpoint whose signatures this process has made or checked, if it is the last one. One from the
// register has to contain the one before it first (leave).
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

// contradicts returns what can be said against a tree without a proof. What the next epoch says about the last
// one is looked at when it begins (crossing.go).
func (last Signed) contradicts(tree Tree) error {
	switch {
	case last.Size == 0 || tree.Epoch == last.Epoch+1:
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

// check looks at the note of a checkpoint. Whoever can change the register could change what a tree is compared
// with, so the note needs both signatures by keys that K18 publishes or has locked, and has to say what stands beside
// it. The keys are found by what they are and not by their names: a K18 that came back from a backup can give the name
// of a lost one to another key.
func (s *Signer) check(published jose.KeySet, signed Signed) (checkpoint.Opened, error) {
	expected := s.describe(signed.Tree)
	opened, err := checkpoint.OpenAmong(signed.Note, expected.Origin, published.All(), s.locked)
	switch {
	case errors.Is(err, jose.ErrUnconfirmed):
		return opened, fmt.Errorf("%w: the one of %d entries: %w", ErrUnconfirmed, signed.Size, err)
	case err != nil:
		return opened, fmt.Errorf("%w: its note was changed: %w", ErrContradiction, err)
	case opened.Checkpoint != expected:
		return opened, fmt.Errorf("%w: its note is about another tree", ErrContradiction)
	case !slices.EqualFunc(opened.By, signed.Keys, isSame):
		return opened, fmt.Errorf("%w: its note has other keys than the register says", ErrContradiction)
	}
	return opened, nil
}

// compare proves that a tree contains an earlier one of its epoch that was signed.
func (s *Signer) compare(ctx context.Context, published jose.KeySet, earlier Signed, tree Tree) error {
	if _, err := s.check(published, earlier); err != nil {
		return err
	}
	return s.contains(ctx, earlier.Tree, tree)
}

// contains proves that a tree contains an earlier one of its epoch.
func (s *Signer) contains(ctx context.Context, earlier, tree Tree) error {
	var proof []wire.Hash
	if earlier.Size < tree.Size {
		var err error
		if proof, err = s.ports.Log.Consistency(ctx, tree.Epoch, earlier.Size, tree.Size); err != nil {
			return err
		}
	}
	if err := s.describe(tree).Contains(s.describe(earlier), proof); err != nil {
		return fmt.Errorf("%w: %w", ErrContradiction, err)
	}
	return nil
}

// add keeps a new checkpoint and tells the others. When two processes sign at the same moment, that of the
// slower one is dropped, and its next look goes on from the other's.
func (s *Signer) add(ctx context.Context, after Tree, signed Signed, changes ...KeyChange) error {
	err := s.ports.Register.Add(ctx, after, signed, changes...)
	if errors.Is(err, ErrOvertaken) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, change := range changes {
		s.log.Warn("K18 has confirmed the last checkpoint by a locked key, a new one goes on", "entries", change.Size)
	}
	s.announce(ctx, signed)
	return nil
}

// announce tells the others of new checkpoints that are in the register.
func (s *Signer) announce(ctx context.Context, signed ...Signed) {
	for _, each := range signed {
		s.trust(each)
		s.keep(s.proven)
		s.log.Info("checkpoint signed", "entries", each.Size)
		s.send(ctx, "k13.checkpoint.created", struct {
			Epoch uint64    `json:"epoch"`
			Size  uint64    `json:"size"`
			Root  wire.Hash `json:"root"`
		}(each.Tree))
	}
}

// keep remembers the last checkpoint for those who ask how the signing goes.
func (s *Signer) keep(last Signed) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = last
}
