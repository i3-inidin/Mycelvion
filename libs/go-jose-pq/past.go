// Signatures by keys that the key service has locked. A locked key is in no key set, because whoever stole it can sign
// with it. What the key service itself has signed with it is still good, and only the key service knows what that is
// (K18 LLD 4.7).

package jose

import (
	"context"
	"errors"
	"time"
)

// ErrUnconfirmed is wrapped when signatures are by a key that is locked, or by one that the key service does not know,
// and the key service has no record of them. That is no proof that somebody else has made them: the record can be lost
// or too old. So nobody goes on from what was signed, and nobody calls it forged.
var ErrUnconfirmed = errors.New("the key service has no record of these signatures")

// LockedKey is a key that nobody may trust any more.
type LockedKey struct {
	PublicKey

	// At is when the key service has locked it, or zero while that is not written down yet. It says nothing about
	// signatures: a leak can be older than the lock.
	At time.Time
}

// Claim is a signature that a key is said to have made over a message.
type Claim struct {
	Key                PublicKey
	Message, Signature []byte
}

// Confirmation is the record that the key service has of signatures.
type Confirmation struct {
	// At is when it has made them.
	At time.Time
	// Instance, Sequence and Hash name the entry in its journal; the hash has the form of the contracts.
	Instance string
	Sequence uint64
	Hash     string
}

// Past says what became of the keys of one purpose. Only the component that signs with the purpose can ask.
type Past interface {
	// LockedKeys returns the keys that are locked.
	LockedKeys(ctx context.Context) ([]LockedKey, error)
	// Confirm returns the record of signatures that were made in one call, all of them. The error wraps
	// ErrUnconfirmed when there is none. Whoever asks has checked the signatures with the keys before: the record
	// names a key only by its identifier.
	Confirm(ctx context.Context, claims []Claim) (Confirmation, error)
}
