// What the chain does with a log after a start: it goes on only from the tree that was signed last
// (K13 LLD 4.1 and 6.1).

package chain_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// register has the trees of all epochs that were signed, in this order. The lock of the state with which a chain
// was started guards it.
type register struct {
	trees []signature
	// refusal is the answer to every question, if there is one. ErrUnrecorded comes with the tree.
	refusal error
}

// signature is a tree that was signed.
type signature struct {
	chain.Signed
	stamped bool
}

// memoryCheckpoints implements chain.Checkpoints.
type memoryCheckpoints struct{ *state }

func (c memoryCheckpoints) Latest(_ context.Context, among chain.Which) (chain.Signed, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if failed, _ := c.fails(); failed {
		return chain.Signed{}, errStore
	}
	if c.signed.refusal != nil && !errors.Is(c.signed.refusal, chain.ErrUnrecorded) {
		return chain.Signed{}, c.signed.refusal
	}
	for _, each := range slices.Backward(c.signed.trees) {
		if (among.Epoch == 0 || each.Epoch == among.Epoch) && (among.Within == 0 || each.Size <= among.Within) &&
			(each.stamped || !among.Stamped) {
			return each.Signed, c.signed.refusal
		}
	}
	return chain.Signed{}, chain.ErrUnsigned
}

// treeOf returns what a checkpoint says about entries.
func treeOf(contents [][]byte) chain.Signed {
	return chain.Signed{Epoch: 1, Size: uint64(len(contents)), Root: rootOf(contents)}
}

// answers makes a tree the only one that was signed, or refuses every answer.
func (s *state) answers(tree chain.Signed, refusal error) {
	s.signed.trees, s.signed.refusal = []signature{{tree, false}}, refusal
}

// sign signs the tree of an epoch as it is now.
func (s *state) sign() {
	if len(s.log) > 0 {
		tree := chain.Signed{Epoch: s.epoch, Size: uint64(len(s.log)), Root: rootOf(s.log)}
		s.signed.trees = append(s.signed.trees, signature{tree, false})
	}
}

func TestTheLogHasToContainTheTreeThatWasSignedLast(t *testing.T) {
	other := wire.SHA256([]byte("another tree"))
	for name, test := range map[string]struct {
		// last answers when three entries are in the log.
		last func(log [][]byte) (chain.Signed, error)
		// reason is why nothing is taken, or empty.
		reason chain.Reason
	}{
		"nothing was signed": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{}, chain.ErrUnsigned
		}, ""},
		"the tree of now": {func(log [][]byte) (chain.Signed, error) {
			return treeOf(log), nil
		}, ""},
		"an earlier tree": {func(log [][]byte) (chain.Signed, error) {
			return treeOf(log[:1]), nil
		}, ""},
		"a larger tree": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{Epoch: 1, Size: 4, Root: other}, nil
		}, chain.Consistency},
		"other entries": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{Epoch: 1, Size: 2, Root: other}, nil
		}, chain.Consistency},
		"another epoch": {func(log [][]byte) (chain.Signed, error) {
			return chain.Signed{Epoch: 2, Size: 3, Root: rootOf(log)}, nil
		}, chain.Consistency},
		"a forged checkpoint": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{}, fmt.Errorf("%w: its signatures do not hold", chain.ErrContradiction)
		}, chain.Consistency},
		"a checkpoint without a record": {func(log [][]byte) (chain.Signed, error) {
			return treeOf(log[:1]), chain.ErrUnrecorded
		}, chain.CheckpointKey},
		"a checkpoint by an unknown key": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{}, chain.ErrUnrecorded
		}, chain.CheckpointKey},
		"other entries and no record": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{Epoch: 1, Size: 2, Root: other}, chain.ErrUnrecorded
		}, chain.Consistency},
		"no answer": {func([][]byte) (chain.Signed, error) {
			return chain.Signed{}, errStore
		}, chain.Log},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				over := newState(1)
				running, stop := start(t, over)
				for _, key := range []string{"1", "2", "3"} {
					write(t, running, draft(key, "a"))
				}
				stop()
				over.calls = nil
				over.answers(test.last(over.log))
				running, stop = start(t, over)
				defer stop()
				if test.reason == "" {
					if place := write(t, running, draft("4", "a")); place[0].Sequence != 3 {
						t.Errorf("place %v", place)
					}
					return
				}
				time.Sleep(time.Minute)
				if reason := halted(t, running); reason != test.reason {
					t.Errorf("reason %s", reason)
				}
				if len(over.calls) != 0 {
					t.Errorf("%v, although this may be the wrong log", over.calls)
				}
			})
		})
	}
}

// The index still has the last round, and without the checkpoint the chain would append it again.
func TestALogThatLostSignedEntriesIsNotContinued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		write(t, running, draft("1", "a"))
		write(t, running, draft("2", "b"))
		stop()
		over.sign()
		whole := slices.Clone(over.log)
		over.log = over.log[:1]
		running, stop = start(t, over)
		defer stop()
		if reason := halted(t, running); reason != chain.Consistency || len(over.log) != 1 {
			t.Errorf("reason %s with %d entries in the log", reason, len(over.log))
		}
		over.set(func() { over.log = whole }) // the right volume is back
		time.Sleep(2 * time.Second)
		if place := write(t, running, draft("3", "c")); place[0].Sequence != 2 {
			t.Errorf("place %v", place)
		}
	})
}

func TestTheLastCheckpointIsNeededOnlyAfterAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := newState(1)
		running, stop := start(t, over)
		defer stop()
		write(t, running, draft("1", "a"))
		over.set(func() {
			over.chance = 1
			over.answers(chain.Signed{}, errStore)
		})
		time.Sleep(6 * time.Second)
		if reason := halted(t, running); reason != chain.Log {
			t.Errorf("reason %s", reason)
		}
		over.set(func() { over.chance = 0 })
		time.Sleep(2 * time.Second)
		write(t, running, draft("2", "b")) // although nobody answers for checkpoints
	})
}

// K18 was restored as well and has no record of the last checkpoint. That one can only say that more is lost, so the
// way out of a loss stays open.
func TestAnEpochBeginsAlsoWhenK18HasNoRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := unrecorded(t)
		running, stop := start(t, over)
		defer stop()
		if epoch, head := running.Position(); epoch != 2 || head.Size != 1 {
			halt, _ := running.Halted()
			t.Fatalf("epoch %d with %d entries: %v", epoch, head.Size, halt)
		}
		if said := over.next.beginning(t); said.LostFrom != 2 || said.LostTo != 3 {
			t.Errorf("it says %+v", said)
		}
		for _, size := range []string{"of 1 entries of epoch 1", "of 4 entries of epoch 1"} {
			names(t, running, size) // the first is about what came back, and the other one about lost entries
		}
	})
}

// unrecorded returns a state that lacks entries and may begin an epoch. K18 has no record of the last checkpoint.
func unrecorded(t *testing.T) *state {
	t.Helper()
	over := four(t)
	over.signs(0, 1, 4)
	over.signed.refusal = chain.ErrUnrecorded
	over.loses(2, 2)
	over.may = permission(2)
	return over
}

// isSilent checks that an administrator reads of no checkpoint without a record while the epoch waits.
func isSilent(t *testing.T, running *chain.Chain) {
	t.Helper()
	if notice := running.Confirmed(); notice == nil || strings.Contains(notice.Error(), "K18 has no record") {
		t.Errorf("an administrator reads %v", notice)
	}
}

// The signer has not written yet that it goes on from the checkpoint. When it has, and K18 does confirm it by then,
// that counts.
func TestAnotherStartNamesACheckpointWithoutARecordAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := unrecorded(t)
		_, stop := start(t, over)
		stop()
		running, stop := start(t, over.next)
		defer stop()
		names(t, running, "K18 has no record of the checkpoint of 4 entries of epoch 1")
		write(t, running, goneOn(t, over.signed.trees[1].Signed, true))
		isSilent(t, running)
	})
}

// K18 gets a newer state while the epoch cannot begin.
func TestWhatK18ConfirmsLaterIsNotNamed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		over := unrecorded(t)
		next := over.successor()
		over.next, next.chance = next, 1
		running, stop := start(t, over)
		defer stop()
		time.Sleep(5 * time.Second)
		if epoch, _ := running.Position(); epoch != 1 {
			t.Fatalf("epoch %d has begun without its stores", epoch)
		}
		over.set(func() { over.signed.refusal = nil })
		next.set(func() { next.chance = 0 })
		time.Sleep(2 * time.Second)
		if epoch, _ := running.Position(); epoch != 2 {
			t.Fatalf("epoch %d", epoch)
		}
		isSilent(t, running)
	})
}
