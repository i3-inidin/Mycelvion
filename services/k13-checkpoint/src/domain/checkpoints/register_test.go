// The register of a stage: one in memory, with the rules of the real one.

package checkpoints_test

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

// find returns the place of the checkpoint of a tree in the register, or where it belongs. The caller holds the
// lock.
func (s *stage) find(of checkpoints.Tree) (place int, found bool) {
	return slices.BinarySearchFunc(s.kept, of, func(each checkpoints.Signed, of checkpoints.Tree) int {
		return cmp.Or(cmp.Compare(each.Epoch, of.Epoch), cmp.Compare(each.Size, of.Size))
	})
}

// insert puts a checkpoint in its place if there is none of that size. The caller holds the lock.
func (s *stage) insert(next checkpoints.Signed) {
	if place, found := s.find(next.Tree); !found {
		s.kept = slices.Insert(s.kept, place, next)
	}
}

// last returns the last checkpoint of those that are looked at; its size is zero if there is none. The caller
// holds the lock.
func (s *stage) last(of checkpoints.Which) checkpoints.Signed {
	for _, each := range slices.Backward(s.kept) {
		if (of.Epoch == 0 || each.Epoch == of.Epoch) && (of.Within == 0 || each.Size <= of.Within) &&
			(!of.Stamped || s.isStamped(each.Tree, of.Until)) {
			return each
		}
	}
	return checkpoints.Signed{}
}

// isStamped reports whether the checkpoint of a tree has a time stamp, and one from before a time if that is not
// zero. The caller holds the lock.
func (s *stage) isStamped(of checkpoints.Tree, until wire.Timestamp) bool {
	at, found := s.stamped[of]
	return found && (until.IsZero() || !at.After(until.Time))
}

func (s *stage) Last(_ context.Context, of checkpoints.Which) (checkpoints.Signed, error) {
	defer s.mu.Unlock()
	if err := s.use("last"); err != nil {
		return checkpoints.Signed{}, err
	}
	found := s.last(of)
	if found.Size == 0 {
		return checkpoints.Signed{}, checkpoints.ErrNotFound
	}
	return found, nil
}

func (s *stage) Find(context.Context, uint64, uint64) (checkpoints.Signed, error) {
	return checkpoints.Signed{}, errors.New("a signer never looks for the checkpoint of one size")
}

func (s *stage) Add(
	_ context.Context, after checkpoints.Tree, next checkpoints.Signed, changes ...checkpoints.KeyChange,
) error {
	defer s.mu.Unlock()
	if err := s.use("add"); err != nil {
		return err
	}
	if s.last(checkpoints.Which{}).Tree != after {
		return checkpoints.ErrOvertaken
	}
	s.kept, s.changes = append(s.kept, next), append(s.changes, changes...)
	return nil
}

func (s *stage) Keep(_ context.Context, known checkpoints.Known) error {
	defer s.mu.Unlock()
	if err := s.use("keep"); err != nil {
		return err
	}
	s.insert(known.Signed)
	if place, _ := s.find(known.Tree); s.kept[place].Root != known.Root {
		return checkpoints.ErrContradiction
	}
	return nil
}

func (s *stage) Cross(_ context.Context, crossing checkpoints.Crossing) error {
	defer s.mu.Unlock()
	if err := s.use("cross"); err != nil {
		return err
	}
	if s.last(checkpoints.Which{}).Tree != crossing.After {
		return checkpoints.ErrOvertaken
	}
	epoch := crossing.Restored.Epoch
	if closed, ended := s.closed[epoch]; ended && closed != crossing.Closed {
		return checkpoints.ErrContradiction
	}
	s.closed[epoch] = crossing.Closed
	for _, next := range crossing.Checkpoints {
		s.insert(next)
	}
	s.changes = append(s.changes, crossing.Changes...)
	return nil
}

func (s *stage) Closed(_ context.Context, epoch uint64) (checkpoints.Closed, error) {
	defer s.mu.Unlock()
	if err := s.use("closed"); err != nil {
		return checkpoints.Closed{}, err
	}
	closed, ended := s.closed[epoch]
	if !ended {
		return checkpoints.Closed{}, checkpoints.ErrNotFound
	}
	return closed, nil
}
