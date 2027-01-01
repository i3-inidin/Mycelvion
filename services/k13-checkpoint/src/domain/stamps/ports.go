// Package stamps gets time stamps for the checkpoints from authorities outside of the installation, so
// that not only our own keys say when a checkpoint existed (K13 LLD 4.2). Checkpoints never wait for that.
// Where a time stamp is missing for too long, the evidence chain says so.
package stamps

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/domain/checkpoints"
)

var (
	// ErrOutage is wrapped by every error that says that an authority answered without a valid time stamp.
	ErrOutage = errors.New("the authority answered without a valid time stamp")
	// ErrNotFound says that there is no such time stamp.
	ErrNotFound = errors.New("there is no such time stamp")
)

// Stamp is a time stamp over the note of a checkpoint. The checkpoints before it in the same epoch are part
// of that one, so it is evidence for them too. The first one of an epoch is also evidence for what came back of
// the epoch before, because the first entry says what that is (K13 LLD 6.1).
type Stamp struct {
	Epoch uint64
	Size  uint64
	// Provider is the host name of the authority.
	Provider string
	// Token is what the authority has signed (RFC 3161).
	Token []byte
	// Time is when the authority saw the note, by its clock, and Received when we got the token, by ours.
	Time, Received wire.Timestamp
}

// Reason says why time stamps are missing (system.timestamp.gap in k13.event-types.v1).
type Reason string

// The reasons. Offline means that no authority was set or none could be reached, or that this unit did not
// run; Outage that one answered, but without a valid time stamp.
const (
	Offline Reason = "offline"
	Outage  Reason = "provider_outage"
)

// Gap is a period in which checkpoints waited for a time stamp for too long. In this form it stands in the
// evidence chain.
type Gap struct {
	// From is when the first of those checkpoints was signed.
	From wire.Timestamp `json:"from"`
	// To is when the time stamp came that covers all of them. It is absent as long as there is none.
	To     wire.Timestamp `json:"to,omitzero"`
	Reason Reason         `json:"reason"`
}

// State is how far the time stamps have come.
type State struct {
	// Checkpoint is the last one that was signed; its size is zero if there is none.
	Checkpoint checkpoints.Signed
	// Stamp is the last time stamp; its size is zero if there is none.
	Stamp Stamp
	// Since is when the first checkpoint after the last time stamp was signed. It is zero if there is none.
	Since wire.Timestamp
	// Gap is the one that has not ended yet, or nil.
	Gap *Gap
}

// Entry is what the evidence chain gets to know about a change.
type Entry struct {
	Type string
	// Version is that of the type when the register has taken the entry, which can wait there. Before, it is zero.
	Version int
	Fields  any
}

// Register keeps the time stamps beside the checkpoints. The entries that come with a change are written
// down together with it, and reach the evidence chain as soon as that takes them.
type Register interface {
	// State returns how far the time stamps have come.
	State(ctx context.Context) (State, error)
	// Covering returns the first time stamp over a tree or over a later one of its epoch that provably contains
	// it, or ErrNotFound.
	Covering(ctx context.Context, of checkpoints.Tree) (Stamp, error)
	// Add adds a time stamp and ends the gap, if there is one. It returns false, and changes nothing, if
	// that checkpoint has one already.
	Add(ctx context.Context, stamp Stamp, entries ...Entry) (bool, error)
	// Begin adds a gap. It changes nothing if there is one that has not ended.
	Begin(ctx context.Context, gap Gap, entries ...Entry) error
}

// Authority gives time stamps.
type Authority interface {
	// Stamp returns a time stamp over a text, with its provider, token and time.
	Stamp(ctx context.Context, text []byte) (Stamp, error)
}
