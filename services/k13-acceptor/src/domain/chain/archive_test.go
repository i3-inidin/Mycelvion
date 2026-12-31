// The stores of other epochs in memory: of those that have ended, and of the next one.

package chain_test

import (
	"context"
	"fmt"
	"maps"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
)

// successor returns the state of the next epoch, in which nothing has happened yet.
func (s *state) successor() *state {
	next := newState(1)
	next.epoch, next.people, next.signed, next.may = s.epoch+1, s.people, s.signed, s.may
	next.past = map[uint64]*state{s.epoch: s}
	maps.Copy(next.past, s.past)
	return next
}

// memoryArchive implements chain.Archive.
type memoryArchive struct{ *state }

func (a memoryArchive) Ended(number, size uint64, root wire.Hash) (chain.Index, chain.Record, error) {
	ended, there := a.past[number]
	if number == a.epoch {
		ended, there = a.state, true // the chain has gone on in the next one
	}
	if !there {
		return nil, nil, fmt.Errorf("epoch %d: %w", number, chain.ErrContradiction)
	}
	return memoryIndex{ended}, memoryRecord{memoryTree{ended}, size, root}, nil
}

func (a memoryArchive) Begin(number uint64) (chain.Index, chain.Tree, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if failed, _ := a.fails(); failed {
		return nil, nil, errStore
	}
	if a.next == nil {
		a.next = a.successor()
	}
	if a.next.epoch != number {
		return nil, nil, fmt.Errorf("epoch %d after epoch %d", number, a.epoch)
	}
	return memoryIndex{a.next}, memoryTree{a.next}, nil
}

// memoryRecord is the log of an epoch that has ended, with the tree that the next one says is left.
type memoryRecord struct {
	memoryTree
	size uint64
	root wire.Hash
}

func (r memoryRecord) Root(ctx context.Context, of uint64) (wire.Hash, error) {
	left, err := r.memoryTree.Root(ctx, r.size)
	if err != nil {
		return "", err
	}
	if left != r.root || of > r.size {
		return "", fmt.Errorf("tree of %d entries: %w", of, chain.ErrContradiction)
	}
	return r.memoryTree.Root(ctx, of)
}
