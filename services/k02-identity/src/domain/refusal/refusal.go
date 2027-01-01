// Package refusal has the answers of K02 to requests that its rules do not allow, by the names of the
// contract k02.errors.v1. The interface makes an error of the contract of each.
package refusal

import (
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Reason is the <class>.<reason> of an error in the catalogue of K02.
type Reason string

// The reasons.
const (
	NotFound          Reason = "invalid.not_found"
	InvalidAgent      Reason = "invalid.agent"
	InvalidDelegation Reason = "invalid.delegation"
	Denied            Reason = "forbidden.denied"
	SignInTooOld      Reason = "forbidden.sign_in_too_old"
	Changed           Reason = "conflict.changed_meanwhile"
	Known             Reason = "conflict.known_already"
	WrongState        Reason = "conflict.state"
	NotBuilt          Reason = "unavailable.not_built"
)

// Refusal is the answer to a request that the rules do not allow. The detail is for the caller.
type Refusal struct {
	Reason Reason
	Detail string
}

// Error implements error.
func (r *Refusal) Error() string { return r.Detail }

// New returns a refusal.
func New(reason Reason, detail string) error {
	return &Refusal{Reason: reason, Detail: detail}
}

// Unknown is the answer about something that does not exist, or that the caller may not see.
func Unknown() error {
	return New(NotFound, "it does not exist, or the caller may not see it")
}

// Denial says that K03 does not let the person behind the call do something.
type Denial struct {
	// Evidence is the entry in which K03 recorded its decision.
	Evidence wire.EvidenceRef
}

// Error implements error.
func (d *Denial) Error() string { return "k03 denies it" }

// IsDenial reports whether an error is a denial of K03, and not a question that nobody has answered.
func IsDenial(err error) bool {
	var denial *Denial
	return errors.As(err, &denial)
}
