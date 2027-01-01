// What the chain needs from others: its two stores, the log, which is the truth, and the index, which
// finds entries and holds the content of a round until the log has it (K13 LLD 1 and 3.1), those of the epochs
// that have ended, the keys of personal parts, and what was signed last.

package chain

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/entry"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/intake"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/domain/personal"
)

// ErrContradiction is wrapped when log, tree and index do not say the same. Nobody but K13 writes
// them, so one of them was changed, lost or restored from outside.
var ErrContradiction = errors.New("the stores of the evidence chain contradict each other")

// ErrIncomplete is wrapped when the index lacks entries that the chain has confirmed, for example after
// a restore of the database. The writer fills it from the log.
var ErrIncomplete = errors.New("the index lacks entries")

// ErrUnsigned is returned when no tree among those asked for was signed.
var ErrUnsigned = errors.New("there is no such checkpoint")

// ErrUnrecorded is wrapped when a checkpoint is by a key that K18 has locked or does not know, and K18 has no record of
// its signatures. Somebody else can have signed it, and K18 can have lost the record: nobody knows.
var ErrUnrecorded = errors.New("K18 has no record of the signatures of a checkpoint")

// Ports are what a chain works with. Index and Tree are those of the epoch that takes entries.
type Ports struct {
	// Installation is part of the name of every writer.
	Installation string

	Index       Index
	Tree        Tree
	Archive     Archive
	Keys        personal.Keys
	Checkpoints Checkpoints
	// Draft makes an entry that the chain writes about itself.
	Draft func(kind string, fields any) (intake.Draft, error)
}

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

// Index finds the entries of an epoch. It can be rebuilt from the log, except for the idempotency keys.
type Index interface {
	// Find returns the sequence numbers of those keys that were used by the first entries, up to a size.
	Find(ctx context.Context, size uint64, keys []Key) (map[Key]uint64, error)
	// Reserve records entries with their content, all or none, before they go to the log. It drops
	// the content of all entries before the first one, because the log has it by now. The error wraps
	// ErrIncomplete when the index lacks the entry before the first one, so that it never gets a gap.
	Reserve(ctx context.Context, placed []Placed) error
	// Contents returns the content that is still recorded from a sequence number on, in order.
	Contents(ctx context.Context, from uint64) ([][]byte, error)
	// Restore records entries that the log has and the index lacks.
	Restore(ctx context.Context, placed []Placed) error
	// Size returns the number of entries in the index.
	Size(ctx context.Context) (uint64, error)
	// Differs compares entries of the log with what the index says about them, except for the
	// idempotency keys. It returns the first one about which the two do not agree, if there is one. The
	// error wraps ErrIncomplete when the index ends before it.
	Differs(ctx context.Context, placed []Placed) (sequence uint64, differs bool, err error)
	// Search returns the sequence numbers of the entries that a query selects among the first ones, up to
	// a size, in order. The error wraps ErrIncomplete when the index lacks any of them.
	Search(ctx context.Context, size uint64, query Query) ([]uint64, error)
	// Remember keeps what was found wrong in any epoch over a restart, or nothing any more; Remembered
	// returns it.
	Remember(ctx context.Context, at *Spot) error
	Remembered(ctx context.Context) (*Spot, error)
	// Probe returns an error when the index cannot be written.
	Probe(ctx context.Context) error
}

// Tree is the log of the epoch that takes entries. What it returns is checked against the tree as Size or
// Append have last seen it.
type Tree interface {
	Record
	// Size returns the number of entries. The tree must contain the one seen before. Size waits for an
	// append that is still under way.
	Size(ctx context.Context) (uint64, error)
	// Append adds entries and returns when they are durable and part of a tree that contains the one
	// before. The entries must get the sequence numbers from first on.
	Append(ctx context.Context, first uint64, contents [][]byte) error
	// Probe returns an error when the log cannot be written.
	Probe(ctx context.Context) error
}

// Archive has the stores of the other epochs: what is left of those that have ended, and a place for the next one.
type Archive interface {
	// Ended returns index and log of an epoch, by the size and the root of the tree that is left. What the log
	// returns is checked against this tree.
	Ended(number, size uint64, root wire.Hash) (Index, Record, error)
	// Begin opens index and log of an epoch that is going to take entries. It has not begun as long as the log
	// is empty.
	Begin(number uint64) (Index, Tree, error)
}

// Record is the log of an epoch with the Merkle tree over its entries, for reading. An error wraps
// ErrContradiction when something is missing or does not fit the tree.
type Record interface {
	// Read returns entries.
	Read(ctx context.Context, part Section) ([][]byte, error)
	// Root returns the root the tree had when it was as large as given.
	Root(ctx context.Context, of uint64) (wire.Hash, error)
	// Inclusion returns the proof that an entry is in the tree of a size it had (RFC 9162, 2.1.3).
	Inclusion(ctx context.Context, sequence, of uint64) ([]wire.Hash, error)
	// Consistency returns the proof that the tree of one size it had contains that of a smaller one
	// (RFC 9162, 2.1.4).
	Consistency(ctx context.Context, from, to uint64) ([]wire.Hash, error)
}

// Signed is a tree by what a signed checkpoint says about it.
type Signed struct {
	Epoch uint64
	Size  uint64
	Root  wire.Hash
}

// Which says which checkpoints are looked at. The zero value means all.
type Which struct {
	// Epoch is the only one that counts, and Within the size of the largest tree; zero means any.
	Epoch, Within uint64
	// Stamped leaves out those that have no time stamp of their own.
	Stamped bool
}

// Checkpoints knows what was signed. It is kept apart from log and index, so that nobody who can change
// these can also change what they are compared with (K13 LLD 1.1).
type Checkpoints interface {
	// Latest returns the tree among some that was signed last, or ErrUnsigned. The error wraps ErrContradiction
	// when the signatures of the checkpoint do not hold. When it wraps ErrUnrecorded, there is a tree only if the
	// signatures hold by a locked key. Such a tree can show that a log is wrong, and never that it is right.
	Latest(ctx context.Context, among Which) (Signed, error)
}
