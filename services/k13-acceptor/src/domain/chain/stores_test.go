// Log and index in memory, which can fail in every way the real ones do: before the work, after it
// without saying so, and in the middle.

package chain_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/chain"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal/personaltest"
)

// errStore is the failure of a store.
var errStore = errors.New("the store does not answer")

// state is what survives a restart of an epoch.
type state struct {
	epoch uint64
	// past has the states of the epochs that have ended, by their numbers.
	past map[uint64]*state

	mu sync.Mutex
	// chance is the probability that an operation fails; random decides.
	chance float64
	random *rand.Rand
	// indexDown lets every operation of the index fail.
	indexDown bool
	// calls holds the names of the writing operations in their order.
	calls []string
	// people has the keys of personal parts.
	people *personaltest.Keys
	// last answers for the last checkpoint. Without it there is none.
	last func() (chain.Signed, error)
	// suspect is what the index remembers.
	suspect *chain.Spot

	log      [][]byte
	leaves   []wire.Hash
	keys     map[chain.Key]uint64
	contents map[uint64][]byte
	// changed holds entries that no longer match their leaf in the tree, unreadable those behind an error
	// of the volume.
	changed, unreadable map[uint64]bool
}

func newState(seed uint64) *state {
	return &state{
		epoch: 1, random: rand.New(rand.NewPCG(seed, 0)), //nolint:gosec // a test that can be repeated, no secret
		keys: map[chain.Key]uint64{}, contents: map[uint64][]byte{},
		changed: map[uint64]bool{}, unreadable: map[uint64]bool{}, people: personaltest.New(),
	}
}

// ports returns everything the chain works with.
func (s *state) ports() chain.Ports {
	return chain.Ports{
		Index: memoryIndex{s}, Tree: memoryTree{s}, Archive: memoryArchive{s}, Keys: s.people,
		Checkpoints: memoryCheckpoints{s},
	}
}

// set changes the state between two operations.
func (s *state) set(change func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change()
}

// fails decides whether an operation fails, and whether it does its work before.
func (s *state) fails() (failed, worked bool) {
	return s.random.Float64() < s.chance, s.random.IntN(2) == 0
}

// memoryIndex implements chain.Index.
type memoryIndex struct{ *state }

// fails decides like that of the state, except that the index can be down alone.
func (i memoryIndex) fails() (failed, worked bool) {
	failed, worked = i.state.fails()
	return failed || i.indexDown, worked && !i.indexDown
}

func (i memoryIndex) Find(_ context.Context, size uint64, keys []chain.Key) (map[chain.Key]uint64, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return nil, errStore
	}
	found := map[chain.Key]uint64{}
	for _, key := range keys {
		if sequence, used := i.keys[key]; used && sequence < size {
			found[key] = sequence
		}
	}
	return found, nil
}

func (i memoryIndex) Reserve(_ context.Context, placed []chain.Placed) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.calls = append(i.calls, "reserve")
	failed, worked := i.fails()
	if failed && !worked {
		return errStore
	}
	clear(i.contents)
	for _, each := range placed {
		if err := i.record(each); err != nil {
			return err
		}
		i.contents[each.Sequence] = each.Content
	}
	if failed {
		return errStore
	}
	return nil
}

// record adds a row, with the constraints of the real table.
func (i memoryIndex) record(each chain.Placed) error {
	if each.Sequence != uint64(len(i.leaves)) {
		return fmt.Errorf("row %d after %d rows: %w", each.Sequence, len(i.leaves), chain.ErrIncomplete)
	}
	i.leaves = append(i.leaves, each.Leaf)
	if each.Key == "" {
		return nil
	}
	key := chain.Key{Source: each.Entry.Source, Key: each.Key}
	if _, used := i.keys[key]; used {
		return fmt.Errorf("second row for key %s", each.Key)
	}
	i.keys[key] = each.Sequence
	return nil
}

func (i memoryIndex) Contents(_ context.Context, from uint64) ([][]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return nil, errStore
	}
	var found [][]byte
	for sequence := from; sequence < uint64(len(i.leaves)); sequence++ {
		if content, kept := i.contents[sequence]; kept {
			found = append(found, content)
		}
	}
	return found, nil
}

func (i memoryIndex) Restore(_ context.Context, placed []chain.Placed) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, each := range placed {
		if err := i.record(each); err != nil {
			return err
		}
	}
	return nil
}

func (i memoryIndex) Size(context.Context) (uint64, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return 0, errStore
	}
	return uint64(len(i.leaves)), nil
}

// Differs compares leaves only; the other columns are tested with the database.
func (i memoryIndex) Differs(_ context.Context, placed []chain.Placed) (uint64, bool, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return 0, false, errStore
	}
	for _, each := range placed {
		if each.Sequence >= uint64(len(i.leaves)) {
			return 0, false, fmt.Errorf("row %d of %d: %w", each.Sequence, len(i.leaves), chain.ErrIncomplete)
		}
		if i.leaves[each.Sequence] != each.Leaf {
			return each.Sequence, true, nil
		}
	}
	return 0, false, nil
}

func (i memoryIndex) Remember(_ context.Context, at *chain.Spot) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return errStore
	}
	i.suspect = at
	return nil
}

func (i memoryIndex) Remembered(context.Context) (*chain.Spot, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return nil, errStore
	}
	return i.suspect, nil
}

// Search returns the entries from the first one on; what else a query can name is tested with the
// database.
func (i memoryIndex) Search(_ context.Context, size uint64, query chain.Query) ([]uint64, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return nil, errStore
	}
	if uint64(len(i.leaves)) < size {
		return nil, fmt.Errorf("%d rows of %d: %w", len(i.leaves), size, chain.ErrIncomplete)
	}
	var found []uint64
	for sequence := query.First; sequence < size && uint64(len(found)) < query.Limit; sequence++ {
		found = append(found, sequence)
	}
	return found, nil
}

func (i memoryIndex) Probe(context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if failed, _ := i.fails(); failed {
		return errStore
	}
	return nil
}

// memoryTree implements chain.Tree.
type memoryTree struct{ *state }

func (t memoryTree) Size(context.Context) (uint64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if failed, _ := t.fails(); failed {
		return 0, errStore
	}
	return uint64(len(t.log)), nil
}

func (t memoryTree) Append(_ context.Context, first uint64, contents [][]byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, "append")
	if first != uint64(len(t.log)) {
		return fmt.Errorf("place %d instead of %d: %w", len(t.log), first, chain.ErrContradiction)
	}
	if failed, _ := t.fails(); failed {
		// The real log takes a round in one or two steps, so any part of it may be there.
		t.log = append(t.log, contents[:t.random.IntN(len(contents)+1)]...)
		return errStore
	}
	t.log = append(t.log, contents...)
	return nil
}

func (t memoryTree) Read(_ context.Context, part chain.Section) ([][]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if failed, _ := t.fails(); failed {
		return nil, errStore
	}
	end := part.First + part.Count
	if end > uint64(len(t.log)) {
		return nil, fmt.Errorf("entries up to %d of %d: %w", end, len(t.log), chain.ErrContradiction)
	}
	for sequence := part.First; sequence < end; sequence++ {
		if t.unreadable[sequence] {
			return nil, errStore
		}
		if t.changed[sequence] {
			return nil, fmt.Errorf("entry %d: %w", sequence, chain.ErrContradiction)
		}
	}
	return slices.Clone(t.log[part.First:end]), nil
}

// Root returns something made from the first entries. Real roots and proofs are tested with the files.
func (t memoryTree) Root(_ context.Context, of uint64) (wire.Hash, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if failed, _ := t.fails(); failed {
		return "", errStore
	}
	if of > uint64(len(t.log)) || len(t.changed) > 0 {
		return "", fmt.Errorf("tree of %d entries: %w", of, chain.ErrContradiction)
	}
	return rootOf(t.log[:of]), nil
}

// rootOf returns what stands for the root of a tree here.
func rootOf(contents [][]byte) wire.Hash {
	return wire.SHA256(bytes.Join(contents, nil))
}

func (t memoryTree) Inclusion(ctx context.Context, _, of uint64) ([]wire.Hash, error) {
	root, err := t.Root(ctx, of)
	return []wire.Hash{root}, err
}

func (t memoryTree) Consistency(ctx context.Context, _, to uint64) ([]wire.Hash, error) {
	root, err := t.Root(ctx, to)
	return []wire.Hash{root}, err
}

func (t memoryTree) Probe(context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if failed, _ := t.fails(); failed {
		return errStore
	}
	return nil
}

// memoryArchive implements chain.Archive.
type memoryArchive struct{ *state }

func (a memoryArchive) Ended(number, size uint64, root wire.Hash) (chain.Index, chain.Record, error) {
	ended, there := a.past[number]
	if !there {
		return nil, nil, fmt.Errorf("epoch %d: %w", number, chain.ErrContradiction)
	}
	return memoryIndex{ended}, memoryRecord{memoryTree{ended}, size, root}, nil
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

// broken returns what is wrong with the chain in the log, or nil.
func (s *state) broken() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := entry.Empty
	for sequence, content := range s.log {
		stored, err := entry.Parse(content)
		if err != nil {
			return err
		}
		if stored.Previous != previous {
			return fmt.Errorf("entry %d does not name the one before it", sequence)
		}
		previous = entry.Leaf(content)
		if sequence >= len(s.leaves) || s.leaves[sequence] != previous {
			return fmt.Errorf("entry %d is not in the index", sequence)
		}
	}
	if len(s.leaves) != len(s.log) {
		return fmt.Errorf("%d rows for %d entries", len(s.leaves), len(s.log))
	}
	return nil
}
