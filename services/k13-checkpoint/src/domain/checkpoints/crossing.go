// The change to the next epoch. After a restore that has lost entries the acceptor begins a new tree, whose first
// entry says what is lost (K13 LLD 6.1). The signer takes that only if it says no less than what was signed before.

package checkpoints

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// restoreType is the type of the entry with which every epoch after the first one begins.
	restoreType = "system.restore"
	// acceptor is the name in the certificate of the only unit that writes that entry.
	acceptor = "k13"
	// late is how long before that entry a time stamp can have come without being named there. The acceptor asks
	// which one was the last and then writes the entry, while this unit goes on asking for time stamps.
	late = time.Hour
)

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

	// written is the time of the entry.
	written wire.Timestamp
}

// closes returns how the epoch before has ended, according to this entry.
func (r restore) closes() Closed {
	return Closed{Restored: Tree{r.Epoch - 1, r.RestoredSize, r.RestoredRoot}, Reached: r.LostTo + 1}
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
	published, err := s.ports.Keys.Published(ctx, s.since)
	if err != nil {
		return err
	}
	said, err := s.begins(ctx, tree)
	if err != nil {
		return err
	}
	crossing := Crossing{Closed: said.closes(), After: last.Tree}
	if err := s.admits(ctx, published, said, &crossing); err != nil {
		return err
	}
	if err := s.remains(ctx, published, &crossing); err != nil {
		return err
	}
	if last.Epoch == tree.Epoch {
		err = s.compare(ctx, published, last, tree)
	} else {
		var first Signed
		first, err = s.seal(ctx, published, tree)
		crossing.Checkpoints = append(crossing.Checkpoints, first)
	}
	if err != nil {
		return err
	}
	return s.enter(ctx, said, crossing)
}

// enter gives the register a new epoch and tells the others.
func (s *Signer) enter(ctx context.Context, said restore, crossing Crossing) error {
	if len(crossing.Checkpoints) == 0 {
		crossing.Changes = nil // nothing was signed, so nothing goes on from them
	} else {
		signedBy(crossing.Changes, crossing.Checkpoints[0].Keys)
	}
	err := s.ports.Register.Cross(ctx, crossing)
	if errors.Is(err, ErrOvertaken) {
		return nil
	}
	if err != nil {
		return err
	}
	s.log.Warn("a new epoch has begun, because a restore has lost entries", "count",
		crossing.Reached-said.LostFrom)
	s.tell(crossing.Changes)
	s.announce(ctx, crossing.Checkpoints...)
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
		Type   string         `json:"type"`
		Source string         `json:"source"`
		Time   wire.Timestamp `json:"time"`
		Fields restore        `json:"fields"`
	}
	err = json.Unmarshal(first.Content, &entry)
	if err != nil || entry.Type != restoreType || entry.Time.IsZero() || entry.Fields.Epoch != tree.Epoch {
		return restore{}, fmt.Errorf("%w: epoch %d does not begin with an entry %s about itself", ErrContradiction,
			tree.Epoch, restoreType)
	}
	if entry.Source != "spiffe://"+s.installation+"/"+acceptor {
		return restore{}, fmt.Errorf("%w: the first entry of epoch %d is by %.120q, and only %s may write it",
			ErrContradiction, tree.Epoch, entry.Source, acceptor)
	}
	entry.Fields.written = entry.Time
	return entry.Fields, nil
}

// admits checks that an epoch says no less than the register knows about what is lost. It may say more: the acceptor
// may still know of entries that were never signed, and a register can be restored as well.
func (s *Signer) admits(ctx context.Context, published jose.KeySet, said restore, crossing *Crossing) error {
	closed := crossing.Closed
	before, err := s.find(ctx, Which{Epoch: closed.Restored.Epoch})
	if err == nil && before.Size > 0 {
		var opened checkpoint.Opened
		if opened, err = s.check(published, before); err == nil {
			err = s.account(ctx, crossing, before, opened)
		}
	}
	if err != nil {
		return err
	}
	if said.LostFrom != said.RestoredSize || closed.Reached <= said.RestoredSize || closed.Reached < before.Size {
		return fmt.Errorf("%w: epoch %d says that %d entries came back and that %d to %d are lost, and a tree "+
			"with %d was signed", ErrContradiction, said.Epoch, said.RestoredSize, said.LostFrom, said.LostTo,
			before.Size)
	}
	if closed.Reached > before.Size {
		s.log.Warn("entries are lost that no checkpoint in the register is about", "count", closed.Reached-before.Size)
	}
	return s.witnesses(ctx, said)
}

// witnesses checks what an epoch says about the last checkpoint with a time stamp. That is the last one that the
// register knows, or an older one if the time stamp came so late that the acceptor may not have heard of it.
func (s *Signer) witnesses(ctx context.Context, said restore) error {
	epoch := said.Epoch - 1
	known, err := s.find(ctx, Which{Epoch: epoch, Stamped: true, Until: wire.At(said.written.Add(-late))})
	if err != nil {
		return err
	}
	var named Signed
	if said.Witnessed > 0 {
		if named, err = s.find(ctx, Which{Epoch: epoch, Stamped: true, Within: said.Witnessed}); err != nil {
			return err
		}
	}
	switch {
	case said.Witnessed < known.Size || said.Witnessed > said.LostTo+1:
		return fmt.Errorf("%w: epoch %d says that the last checkpoint with a time stamp is about %d entries, and it "+
			"is about %d", ErrContradiction, said.Epoch, said.Witnessed, known.Size)
	case named.Size == said.Witnessed && named.Root != said.WitnessedRoot:
		return fmt.Errorf("%w: epoch %d says that a tree with %d entries has a time stamp, and it is another one",
			ErrContradiction, said.Epoch, said.Witnessed)
	case named.Size < said.Witnessed:
		s.log.Warn("the register does not have the time stamp that the new epoch names", "entries", said.Witnessed)
	}
	return nil
}

// remains proves that what came back contains the last checkpoint about as many entries or fewer. It adds the
// checkpoint of what came back, unless there is one already or nothing came back.
func (s *Signer) remains(ctx context.Context, published jose.KeySet, crossing *Crossing) error {
	restored := crossing.Restored
	if restored.Size == 0 {
		if restored.Root != Nothing {
			return fmt.Errorf("%w: a tree without entries has another root", ErrContradiction)
		}
		return nil
	}
	within, err := s.find(ctx, Which{Epoch: restored.Epoch, Within: restored.Size})
	if err != nil {
		return err
	}
	if within.Size == 0 {
		s.log.Warn("nothing was signed about the entries that came back", "entries", restored.Size)
	} else if err := s.goesOn(ctx, published, within, crossing); err != nil {
		return err
	}
	if within.Size == restored.Size {
		return nil
	}
	signed, err := s.seal(ctx, published, restored)
	if err != nil {
		return err
	}
	crossing.Checkpoints = append(crossing.Checkpoints, signed)
	return nil
}

// goesOn proves that what came back contains a checkpoint, and asks K18 about it if its key is locked.
func (s *Signer) goesOn(ctx context.Context, published jose.KeySet, within Signed, crossing *Crossing) error {
	opened, err := s.check(published, within)
	if err != nil {
		return err
	}
	if err := s.contains(ctx, within.Tree, crossing.Restored); err != nil {
		return err
	}
	return s.account(ctx, crossing, within, opened)
}
