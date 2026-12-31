// What the evidence chain has about secrets, and what holders are told.

package secrets

import (
	"context"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Change is what happened to a secret (field change of k18.secret and of its event).
type Change string

// The changes. Only creation, rotation and destruction are news for the holder.
const (
	Creation    Change = "created"
	Rotation    Change = "rotated"
	Reading     Change = "read"
	Rejection   Change = "refused"
	OverlapEnd  Change = "overlap_ended"
	Destruction Change = "destroyed"
)

// Refusal is why a request does not count (field refusal of k18.secret).
type Refusal string

// The refusals. What K03 denies has its own entry there.
const (
	NotOwner  Refusal = "not_owner"
	OldSignIn Refusal = "sign_in_age"
	ByAgent   Refusal = "agent"
)

// codes are the errors with which the caller learns of a refusal. A stranger learns no more than about
// a secret that does not exist.
var codes = map[Refusal]string{
	NotOwner: "invalid.not_found", OldSignIn: "forbidden.sign_in_age", ByAgent: "forbidden.denied",
}

// Entry has the fields of an entry k18.secret in the evidence chain.
type Entry struct {
	Secret

	Version int     `json:"version,omitzero"`
	Change  Change  `json:"change"`
	Refusal Refusal `json:"refusal,omitzero"`
	// Reader is the workload that got the value or was refused.
	Reader     string    `json:"reader,omitzero"`
	ReasonHash wire.Hash `json:"reason_hash,omitzero"`
}

// Proven is an entry as the evidence chain has it.
type Proven struct {
	Entry

	// Person is who was behind it, if somebody was.
	Person   wire.Pseudonym
	Time     wire.Timestamp
	Evidence wire.EvidenceRef
}

// Chain is the evidence chain with the entries k18.secret.
type Chain interface {
	// Write returns when the chain has confirmed the entry.
	Write(ctx context.Context, entry Entry) (wire.EvidenceRef, error)
	// WriteAll returns when the chain has confirmed every entry.
	WriteAll(ctx context.Context, entries []Entry) error
	// Since gives take every entry since a time, in the order of the chain.
	Since(ctx context.Context, since time.Time, take func(found Proven) error) error
}

// News is what the holder of a secret is told (k18.secret.changed).
type News struct {
	Secret

	Version int    `json:"version"`
	Change  Change `json:"change"`
	// PreviousReadableUntil is the end of the overlap that a rotation has begun.
	PreviousReadableUntil wire.Timestamp `json:"previous_readable_until,omitzero"`
}

// refuse writes down why a request does not count, and returns the refusal.
func refuse(ctx context.Context, chain Chain, problems *problem.Catalogue, entry Entry) error {
	entry.Change = Rejection
	proof, err := chain.Write(ctx, entry)
	if err != nil {
		return err
	}
	return problems.New(codes[entry.Refusal], problem.WithEvidence(proof),
		problem.WithCause(fmt.Errorf("refused because of %s", entry.Refusal)))
}
