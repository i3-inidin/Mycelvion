// The change to the next epoch. After a restore that has lost entries the acceptor begins a new tree, whose first
// entry says what is lost (K13 LLD 6.1). The signer takes that only if it says no less than what was signed before.

package checkpoints

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// restoreType is the type of the entry with which every epoch after the first one begins.
const restoreType = "system.restore"

// restore is what the first entry of an epoch says about the epoch before.
type restore struct {
	Epoch uint64 `json:"epoch"`
	// LostFrom and LostTo are the numbers of the first and of the last entry that is lost.
	LostFrom uint64 `json:"lost_from"`
	LostTo   uint64 `json:"lost_to"`
	// Witnessed is the size of the last checkpoint with a time stamp, or zero if none has one.
	Witnessed     uint64    `json:"last_witnessed_checkpoint"`
	WitnessedRoot wire.Hash `json:"last_witnessed_root"`
	RestoredSize  uint64    `json:"restored_size"`
	RestoredRoot  wire.Hash `json:"restored_root"`
}

// closes returns how the epoch before has ended, according to this entry.
func (r restore) closes() Closed {
	return Closed{Restored: Tree{r.Epoch - 1, r.RestoredSize, r.RestoredRoot}, Signed: r.LostTo + 1}
}

// isNew reports whether the register does not have the beginning of the epoch of a tree.
func (s *Signer) isNew(ctx context.Context, last Signed, tree Tree) (bool, error) {
	if tree.Epoch <= 1 {
		return false, nil
	}
	_, err := s.ports.Register.Closed(ctx, tree.Epoch-1)
	if errors.Is(err, ErrNotFound) {
		return true, nil
	}
	return last.Epoch < tree.Epoch, err
}

// cross gives the register the beginning of an epoch. It signs what is left of the epoch before, so that every
// entry that came back stays provable, and the tree of the new one, so that nobody has to wait for that.
func (s *Signer) cross(ctx context.Context, last Signed, tree Tree) error {
	published, err := s.ports.Keys.Published(ctx)
	if err != nil {
		return err
	}
	said, err := s.begins(ctx, tree)
	if err != nil {
		return err
	}
	if err := s.admits(ctx, published, said); err != nil {
		return err
	}
	closed := said.closes()
	signed, err := s.remains(ctx, published, closed.Restored)
	if err != nil {
		return err
	}
	if last.Epoch == tree.Epoch {
		err = s.compare(ctx, published, last, tree)
	} else {
		var first Signed
		first, err = s.seal(ctx, published, tree)
		signed = append(signed, first)
	}
	if err != nil {
		return err
	}
	err = s.ports.Register.Cross(ctx, Crossing{Closed: closed, After: last.Tree, Checkpoints: signed})
	if errors.Is(err, ErrOvertaken) {
		return nil
	}
	if err != nil {
		return err
	}
	s.log.Warn("a new epoch has begun, because a restore has lost entries", "count", closed.Signed-said.LostFrom)
	s.announce(ctx, signed...)
	return nil
}

// begins returns what the first entry of a tree says, after a proof that it stands there.
func (s *Signer) begins(ctx context.Context, tree Tree) (restore, error) {
	first, err := s.ports.Log.First(ctx, tree)
	if err != nil {
		return restore{}, err
	}
	leaf := wire.SHA256(append([]byte{0}, first.Content...)) // RFC 9162, 2.1.1
	if err := s.describe(tree).Includes(0, leaf, first.Proof); err != nil {
		return restore{}, fmt.Errorf("%w: its first entry: %w", ErrContradiction, err)
	}
	var entry struct {
		Type   string  `json:"type"`
		Fields restore `json:"fields"`
	}
	err = json.Unmarshal(first.Content, &entry)
	if err != nil || entry.Type != restoreType || entry.Fields.Epoch != tree.Epoch {
		return restore{}, fmt.Errorf("%w: epoch %d does not begin with an entry %s about itself", ErrContradiction,
			tree.Epoch, restoreType)
	}
	return entry.Fields, nil
}

// admits checks that an epoch says no less than the register knows: how much was signed before it, and which
// checkpoint is the last one with a time stamp. It may say more, because a register can be restored as well.
func (s *Signer) admits(ctx context.Context, published jose.KeySet, said restore) error {
	closed := said.closes()
	before, err := s.find(ctx, Which{Epoch: closed.Restored.Epoch})
	if err == nil && before.Size > 0 {
		err = s.check(published, before)
	}
	if err != nil {
		return err
	}
	stamped, err := s.find(ctx, Which{Epoch: closed.Restored.Epoch, Stamped: true})
	if err != nil {
		return err
	}
	switch {
	case said.LostFrom != said.RestoredSize || closed.Signed <= said.RestoredSize || closed.Signed < before.Size:
		return fmt.Errorf("%w: epoch %d says that %d entries came back and that %d to %d are lost, and a tree "+
			"with %d was signed", ErrContradiction, said.Epoch, said.RestoredSize, said.LostFrom, said.LostTo,
			before.Size)
	case said.Witnessed < stamped.Size || said.Witnessed > closed.Signed,
		said.Witnessed == stamped.Size && said.WitnessedRoot != stamped.Root:
		return fmt.Errorf("%w: epoch %d says that the last checkpoint with a time stamp is about %d entries, and it "+
			"is about %d", ErrContradiction, said.Epoch, said.Witnessed, stamped.Size)
	case closed.Signed > before.Size || said.Witnessed > stamped.Size:
		s.log.Warn("the register does not have the last checkpoints of the epoch before", "entries", closed.Signed)
	}
	return nil
}

// remains proves that what came back contains the last checkpoint about as many entries or fewer. It returns the
// checkpoint of what came back, or none if there is one already or if nothing came back.
func (s *Signer) remains(ctx context.Context, published jose.KeySet, restored Tree) ([]Signed, error) {
	if restored.Size == 0 {
		if restored.Root != Nothing {
			return nil, fmt.Errorf("%w: a tree without entries has another root", ErrContradiction)
		}
		return nil, nil
	}
	within, err := s.find(ctx, Which{Epoch: restored.Epoch, Within: restored.Size})
	if err != nil {
		return nil, err
	}
	if within.Size == 0 {
		s.log.Warn("nothing was signed about the entries that came back", "entries", restored.Size)
	} else if err := s.compare(ctx, published, within, restored); err != nil {
		return nil, err
	}
	if within.Size == restored.Size {
		return nil, nil
	}
	signed, err := s.seal(ctx, published, restored)
	return []Signed{signed}, err
}
