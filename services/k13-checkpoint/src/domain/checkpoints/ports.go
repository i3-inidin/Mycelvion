// Package checkpoints signs the tree of the evidence chain while it grows (K13 LLD 4.1). It takes the
// word of neither the log nor its own register: a tree is signed only after a proof that it contains the
// last one that was signed, and that one counts only with its signatures.
package checkpoints

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	// ErrContradiction is wrapped by every error that says that the tree does not contain what was
	// signed, or that what was signed is no longer as it was.
	ErrContradiction = errors.New("the tree contradicts the last checkpoint")
	// ErrUnconfirmed is wrapped when the last checkpoint is by a key that K18 has locked, or by one that it does not
	// know, and K18 has no record of the signatures. It can be forged, and K18 can have lost the record: nobody knows.
	ErrUnconfirmed = errors.New("nobody knows whether K18 has signed the last checkpoint")
	// ErrOvertaken says that a newer checkpoint was added after the comparison.
	ErrOvertaken = errors.New("another checkpoint was added meanwhile")
	// ErrNotFound says that there is no such checkpoint.
	ErrNotFound = errors.New("there is no such checkpoint")
)

// Nothing is the root of a tree without entries.
var Nothing = wire.SHA256(nil)

// Tree is the tree of an epoch at a size.
type Tree struct {
	Epoch uint64
	Size  uint64
	Root  wire.Hash
}

// Signed is a tree that was signed.
type Signed struct {
	Tree
	// Note is the signed note. What it says is what was signed; the other fields only help to find it.
	Note []byte
	// Created is when it was signed, by the clock of this unit.
	Created wire.Timestamp
	// Keys are the two public keys whose signatures it has.
	Keys []jose.PublicKey
}

// Log is the evidence chain, as the acceptor answers for it.
type Log interface {
	// Tree returns the tree as it is now.
	Tree(ctx context.Context) (Tree, error)
	// Consistency returns a proof that the tree of an epoch at one size contains that at a smaller one.
	Consistency(ctx context.Context, epoch, from, to uint64) ([]wire.Hash, error)
	// First returns the first entry of a tree.
	First(ctx context.Context, of Tree) (First, error)
}

// First is the first entry of a tree. It counts only with its proof.
type First struct {
	// Content is the canonical form of the entry, over which its leaf is computed.
	Content []byte
	// Proof says that the entry stands at the beginning of the tree.
	Proof []wire.Hash
}

// Which says which checkpoints are looked at. The zero value means all.
type Which struct {
	// Epoch is the only one that counts, and Within the size of the largest tree; zero means any.
	Epoch, Within uint64
	// Stamped leaves out those that have no time stamp of their own.
	Stamped bool
	// Until also leaves out those whose time stamp is later than this; zero means any.
	Until wire.Timestamp
}

// Closed is an epoch that has ended because a restore had lost entries of it (K13 LLD 6.1).
type Closed struct {
	// Restored is the tree that is left of it. If nothing came back, its size is zero and its root Nothing.
	Restored Tree
	// Reached is how many entries it had, as the next epoch says: at least those of the last tree that was signed,
	// and more when the acceptor still knew of them. The entries between the two are lost.
	Reached uint64
}

// Crossing is what the register gets when an epoch has begun after a closed one.
type Crossing struct {
	Closed
	// After is the last tree in the register, with which the new epoch was compared.
	After Tree
	// Checkpoints are those that come with the change: that of what is left of the closed epoch, and the
	// first one of the new epoch. One that is there already is left out.
	Checkpoints []Signed
	// Changes are about the checkpoints by a locked key from which the signing goes on.
	Changes []KeyChange
}

// KeyChangeType is the type of the entry about a change of the key.
const KeyChangeType = "system.checkpoint_key"

// KeyChange is how the signing went on from a checkpoint whose key K18 had locked. In this form it stands in the
// evidence chain.
type KeyChange struct {
	// Epoch, Size and Root are those of the last checkpoint by the locked key.
	Epoch uint64    `json:"epoch"`
	Size  uint64    `json:"size"`
	Root  wire.Hash `json:"root"`
	// Locked are those of its keys that are locked, and LockedAt is when that was done.
	Locked   []string       `json:"locked_keys"`
	LockedAt wire.Timestamp `json:"locked_at"`
	// Keys have signed the next checkpoint.
	Keys []string `json:"keys"`
	// Confirmed says that K18 has made the signatures of the last checkpoint by the locked key. Without that only a new
	// epoch goes on from one, because two people look at it. There is no Record then, and nobody knows who has signed.
	Confirmed bool `json:"confirmed"`
	*Record
}

// Record is the entry in the journal of K18 about a checkpoint.
type Record struct {
	Signed   wire.Timestamp `json:"signed_at"`
	Instance string         `json:"journal_instance"`
	Sequence uint64         `json:"journal_sequence"`
	Hash     wire.Hash      `json:"journal_hash"`
}

// Register keeps what was signed, apart from the log.
type Register interface {
	// Last returns the last checkpoint of those that are looked at, or ErrNotFound.
	Last(ctx context.Context, of Which) (Signed, error)
	// Find returns the checkpoint of a tree size, or ErrNotFound. Epoch zero means that of the last one.
	Find(ctx context.Context, epoch, size uint64) (Signed, error)
	// Add adds a checkpoint if the last one is still the one it was compared with, and returns
	// ErrOvertaken otherwise. It was compared with a tree of size zero if there was none. A change of the key that
	// comes with it is written down together with it, and reaches the evidence chain as soon as that takes it.
	Add(ctx context.Context, after Tree, next Signed, changes ...KeyChange) error
	// Keep adds a checkpoint that was kept outside in its place among the others, together with its time
	// stamp. One that is there already stays as it is. If that one is about another tree, the error is
	// ErrContradiction.
	Keep(ctx context.Context, known Known) error
	// Cross adds what comes with a new epoch, all or nothing, and returns ErrOvertaken like Add. If the epoch
	// before has ended in another way already, the error is ErrContradiction. The changes of the key are written down
	// as Add does.
	Cross(ctx context.Context, crossing Crossing) error
	// Closed returns how an epoch has ended, or ErrNotFound.
	Closed(ctx context.Context, epoch uint64) (Closed, error)
}

// Keys are the keys for checkpoints in K18.
type Keys interface {
	jose.DualSigner
	// Past says which keys are locked, and whether K18 has made a signature with one of them.
	jose.Past
	// Published returns the public keys of all versions that count, as they were at a time or later. With the zero
	// time they may be some minutes old.
	Published(ctx context.Context, since time.Time) (jose.KeySet, error)
}

// Publish sends an event of k13.events.v1.
type Publish func(ctx context.Context, kind string, data any) error
