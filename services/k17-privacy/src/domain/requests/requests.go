// Package requests has the rules of data requests: who is asked when, what a confirmation changes, and
// what is left to do (K17 LLD 3 and 3.3). It knows no database and no other component.
package requests

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	// ErrUnknown is returned for a request that is not there, or that the caller may not know of.
	ErrUnknown = errors.New("there is no such request")
	// ErrOpen is returned when a person has an open request of the same kind.
	ErrOpen = errors.New("there is an open request of this kind")
	// ErrHolder is returned for the confirmation of a component that K17 has not asked.
	ErrHolder = errors.New("the component was not asked")
	// ErrConfirmed is returned for a confirmation that comes after a final one, for an earlier round, or
	// after the end of the request.
	ErrConfirmed = errors.New("there is nothing left to confirm")
	// ErrUnfit is part of the error for a confirmation that does not fit the request.
	ErrUnfit = errors.New("the confirmation does not fit the request")
)

// Kind is what a person wants.
type Kind string

// The kinds of requests (GDPR Art. 15, 17, 16 and 21).
const (
	Access        Kind = "access"
	Erasure       Kind = "erasure"
	Rectification Kind = "rectification"
	Objection     Kind = "objection"
)

// Kinds has all of them.
var Kinds = []Kind{Access, Erasure, Rectification, Objection}

// State is where a request stands. It follows from its parts, nobody sets it.
type State string

// The states of the contract.
const (
	Open               State = "open"
	WaitingForHolders  State = "waiting_for_holders"
	WaitingForDecision State = "waiting_for_decision"
	KeptByLegalHold    State = "kept_by_legal_hold"
	Closing            State = "closing"
	Complete           State = "complete"
	Rejected           State = "rejected"
)

// Request is what a person wants done with their data, and how far it is.
type Request struct {
	ID      wire.ID
	Kind    Kind
	Subject wire.Pseudonym
	// Opener is the subject, or the data protection officer who has opened it for them.
	Opener wire.Pseudonym
	Area   wire.Area
	// Note is what the opener has said. It never leaves K17.
	Note        string
	Opened, Due time.Time
	// Evidence is the entry of the opening, and Resumed that of the last new round.
	Evidence, Resumed wire.EvidenceRef
	// Told says that the first event is out.
	Told bool
	// Delayed is when holders were missing for too long; zero if that has not happened.
	Delayed time.Time
	Ended   time.Time
	Refused bool
	Parts   []Part
	// Keys are the orders to K18 of an erasure, and Erased is the entry that all of them are carried out.
	Keys   []Key
	Erased wire.EvidenceRef
	// Decisions are those of the controller, in their order.
	Decisions []Decision
	// Entries are all entries of K17 about the request, in their order. Its proof package proves them.
	Entries []wire.EvidenceRef
}

// Holder is a component that a new request asks.
type Holder struct {
	Component string
	// First says that it is asked before the others in an erasure.
	First bool
	// Exports says that it can hand over the data of a person.
	Exports bool
	// Rings are the keys of a person that K17 has destroyed after an erasure.
	Rings []Rings
}

// Open returns the request as it begins: with a part for every holder in the order of their names, due in
// a month.
func (r Request) Open(holders []Holder, now time.Time) Request {
	r.Opened, r.Due, r.Parts = now, month(now), make([]Part, len(holders))
	for index, each := range holders {
		r.Parts[index] = Part{
			Component: each.Component, First: each.First && r.Kind == Erasure, Exports: each.Exports,
			State: PartWaiting,
		}
	}
	slices.SortFunc(r.Parts, func(a, b Part) int { return cmp.Compare(a.Component, b.Component) })
	if r.Kind == Erasure {
		r.addKeys(holders, now)
	}
	return r
}

// State returns where the request stands.
func (r *Request) State() State {
	has := func(state PartState) bool {
		return slices.ContainsFunc(r.Parts, func(each Part) bool { return each.State == state })
	}
	switch {
	case r.Refused:
		return Rejected
	case !r.Ended.IsZero():
		return Complete
	case !r.Told:
		return Open
	case has(PartWaiting):
		return WaitingForHolders
	case has(PartPartial):
		return WaitingForDecision
	case has(PartRefused) || r.keepsKeys():
		return KeptByLegalHold
	}
	return Closing
}

// OnBehalf says whether somebody else has opened the request for the person.
func (r *Request) OnBehalf() bool { return r.Opener != r.Subject }

// Change is what happens to a request, as the evidence chain names it.
type Change string

// The changes of a request.
const (
	WasOpened    Change = "opened"
	WasConfirmed Change = "confirmed"
	WasResumed   Change = "resumed"
	WasDelayed   Change = "delayed"
	WasSettled   Change = "settled"
	WasRejected  Change = "rejected"
	WasCompleted Change = "completed"
	WasRepeated  Change = "repeated"
)

// Step is a change of a request with what belongs to it.
type Step struct {
	Change Change
	// Holder is the one that has confirmed or erased again, or whose part is settled; Result is what it says.
	Holder string
	Result Result
	// Reason is the justification of a decision. Only its hash leaves K17.
	Reason string
	// Erase are the objects that a settlement has erased; their number and their hash leave K17.
	Erase []wire.ID
	// Missing are those that a delayed request waits for.
	Missing []string
	// Proof is the hash of the manifest in the proof package of a complete request.
	Proof wire.Hash
}

// month returns the same day of the next month, or its last day if it has no such day.
func month(from time.Time) time.Time {
	next := from.AddDate(0, 1, 0)
	if next.Day() != from.Day() {
		return next.AddDate(0, 0, -next.Day())
	}
	return next
}
