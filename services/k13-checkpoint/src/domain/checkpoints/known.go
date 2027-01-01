// Checkpoints that somebody has kept outside of the installation. When log and register came back from the
// same backup, nothing else shows which entries are lost (K13 LLD 6.1).

package checkpoints

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// errUnread says that nobody has looked yet at what was kept outside.
var errUnread = errors.New("the checkpoints that were kept outside are not in the register yet")

// Known is a checkpoint that was kept outside, with its time stamp if it has one. It comes without its keys:
// those are found among the keys that K18 publishes or has locked. One by a locked key counts like the others, because
// it can only make this unit stricter: nobody goes on from it before K18 has confirmed it.
type Known struct {
	Signed
	// Provider, Token and Stamped are the authority, the time stamp and its time.
	Provider string
	Token    []byte
	Stamped  wire.Timestamp
}

// Complete returns nil as soon as the register has what was kept outside, and before that why it has not.
// Until then its last checkpoint may be older than the last one there is.
func (s *Signer) Complete() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.missing
}

// recall gives the register what was kept outside. That is necessary once.
func (s *Signer) recall(ctx context.Context) error {
	if s.Complete() == nil {
		return nil
	}
	err := s.accept(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.missing = err
	return err
}

// accept looks at the signatures of what was kept outside and adds it to the register.
func (s *Signer) accept(ctx context.Context) error {
	published, err := s.ports.Keys.Published(ctx, s.since)
	if err != nil {
		return err
	}
	for index := range s.known {
		known := &s.known[index]
		if err := known.identify(s.installation, published, s.locked); err != nil {
			return fmt.Errorf("the checkpoint of size %d that was kept outside: %w", known.Size, err)
		}
		s.trust(known.Signed)
		if err := s.ports.Register.Keep(ctx, *known); err != nil {
			return err
		}
	}
	return nil
}

// identify finds out which keys of this installation have signed a checkpoint, and that it says what stands
// beside it.
func (k *Known) identify(installation string, published jose.KeySet, locked []jose.LockedKey) error {
	said, err := checkpoint.OpenAmong(k.Note, checkpoint.Origin(installation, k.Epoch), published.All(), locked)
	if err != nil {
		return err
	}
	if said.Size != k.Size || said.Root != k.Root {
		return fmt.Errorf("%w: its note is about another tree", checkpoint.ErrInvalid)
	}
	k.Keys = said.By
	return nil
}

// trace proves that the evidence chain contains what was kept outside. That, too, is necessary once: from then
// on the last checkpoint stands for all before it.
func (s *Signer) trace(ctx context.Context, tree Tree) error {
	if len(s.known) == 0 {
		return nil
	}
	published, err := s.ports.Keys.Published(ctx, s.since)
	if err != nil {
		return err
	}
	for len(s.known) > 0 {
		if err := s.place(ctx, published, s.known[0].Signed, tree); err != nil {
			return err
		}
		s.known = s.known[1:]
	}
	return nil
}

// place proves that one of them is part of the tree. One of an earlier epoch has to be part of what is left of
// that epoch, or to lie within what the evidence chain itself says is lost.
func (s *Signer) place(ctx context.Context, published jose.KeySet, known Signed, tree Tree) error {
	if known.Epoch == tree.Epoch {
		return s.compare(ctx, published, known, tree)
	}
	closed, err := s.ports.Register.Closed(ctx, known.Epoch)
	switch {
	case err != nil:
		return fmt.Errorf("the checkpoint of size %d that was kept outside is about epoch %d: %w", known.Size,
			known.Epoch, err)
	case known.Size <= closed.Restored.Size:
		return s.compare(ctx, published, known, closed.Restored)
	case known.Size > closed.Reached:
		return fmt.Errorf("%w: a tree of epoch %d with %d entries was signed, and the evidence chain says that only "+
			"those up to %d are lost", ErrContradiction, known.Epoch, known.Size, closed.Reached)
	}
	return nil
}
