// What the chain does with a log after a start: it goes on only from the tree that was signed last
// (K13 LLD 4.1 and 6.1).

package chain_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// memoryCheckpoints implements chain.Checkpoints.
type memoryCheckpoints struct{ *state }

func (c memoryCheckpoints) Latest(context.Context) (chain.Signed, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if failed, _ := c.fails(); failed {
		return chain.Signed{}, errStore
	}
	if c.last == nil {
		return chain.Signed{}, chain.ErrUnsigned
	}
	return c.last()
}

// treeOf returns what a checkpoint says about entries.
func treeOf(contents [][]byte) chain.Signed {
	return chain.Signed{Epoch: 1, Size: uint64(len(contents)), Root: rootOf(contents)}
}

// answers gives the same answer about the last checkpoint from now on.
func (s *state) answers(tree chain.Signed, err error) {
	s.last = func() (chain.Signed, error) { return tree, err }
}

// sign makes the tree there is the last one that was signed.
func (s *state) sign() {
	if len(s.log) > 0 {
		s.answers(treeOf(s.log), nil)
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
