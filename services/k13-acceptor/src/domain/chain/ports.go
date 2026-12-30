// What the chain needs from its two stores: the log, which is the truth, and the index, which finds
// entries and holds the content of a round until the log has it (K13 LLD 1 and 3.1).

package chain

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
)

// ErrContradiction is wrapped when log, tree and index do not say the same. Nobody but K13 writes
// them, so one of them was changed, lost or restored from outside.
var ErrContradiction = errors.New("the stores of the evidence chain contradict each other")

// Key names an entry for repeats: the component that wrote it and its idempotency key.
type Key struct {
	Source, Key string
}

// Section is a run of entries, by the sequence number of the first one and their number.
type Section struct {
	First, Count uint64
}

// Placed is an entry with its place.
type Placed struct {
	Sequence uint64
	Leaf     wire.Hash
	// Key is the idempotency key; it is empty for an entry that was read back from the log.
	Key   string
	Entry entry.Entry
	// Content is the canonical form of the entry.
	Content []byte
}

// Index finds entries. It can be rebuilt from the log, except for the idempotency keys.
type Index interface {
	// Find returns the sequence numbers of those keys that were used before.
	Find(ctx context.Context, keys []Key) (map[Key]uint64, error)
	// Reserve records entries with their content, all or none, before they go to the log. It drops
	// the content of all entries before the first one, because the log has it by now.
	Reserve(ctx context.Context, placed []Placed) error
	// Contents returns the content that is still recorded from a sequence number on, in order.
	Contents(ctx context.Context, from uint64) ([][]byte, error)
	// Restore records entries that the log has and the index lacks.
	Restore(ctx context.Context, placed []Placed) error
	// Size returns the number of entries in the index.
	Size(ctx context.Context) (uint64, error)
	// Leaf returns the leaf of an entry. The error wraps ErrContradiction when the index lacks it.
	Leaf(ctx context.Context, sequence uint64) (wire.Hash, error)
	// Probe returns an error when the index cannot be written.
	Probe(ctx context.Context) error
}

// Tree is the log with the Merkle tree over its entries.
type Tree interface {
	// Size returns the number of entries. It waits for an append that is still under way.
	Size(ctx context.Context) (uint64, error)
	// Append adds entries and returns when they are durable and part of the tree. The error wraps
	// ErrContradiction when they do not get the sequence numbers from first on.
	Append(ctx context.Context, first uint64, contents [][]byte) error
	// Read returns entries of the log while it has the given size, each checked against its leaf in
	// the tree. The error wraps ErrContradiction when an entry is missing or differs from its leaf.
	Read(ctx context.Context, size uint64, part Section) ([][]byte, error)
	// Probe returns an error when the log cannot be written.
	Probe(ctx context.Context) error
}
