// Package holds has the rules of legal holds: what keeps data, and which change needs a second person
// (K17 LLD 3.1). It knows no database and no other component.
package holds

import (
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// reviewMonths is the time after which somebody has to look whether a hold is still needed.
const reviewMonths = 6

var (
	// ErrUnknown is returned for a hold that is not there, or not in the area of the caller.
	ErrUnknown = errors.New("there is no such legal hold")
	// ErrState is returned for a decision that does not fit the state of the hold.
	ErrState = errors.New("the decision does not fit the state of the legal hold")
	// ErrSecondPerson is returned when somebody confirms their own proposal.
	ErrSecondPerson = errors.New("whoever proposed it cannot confirm it")
	// ErrReview is returned for a review date that is not in the future.
	ErrReview = errors.New("the review date has to be in the future")
)

// State is where a hold stands.
type State string

// The states. Active and ReleaseProposed keep data.
const (
	Proposed        State = "proposed"
	Active          State = "active"
	ReleaseProposed State = "release_proposed"
	Released        State = "released"
	Rejected        State = "rejected"
)

// Decision is what a person decides about a hold.
type Decision string

// The decisions of the contract.
const (
	Confirm        Decision = "confirm"
	Reject         Decision = "reject"
	ProposeRelease Decision = "propose_release"
	ConfirmRelease Decision = "confirm_release"
)

// Change is what a decision has done, as the history of the hold and the evidence chain name it.
type Change string

// The changes of a hold.
const (
	Proposal         Change = "proposed"
	Confirmation     Change = "confirmed"
	Rejection        Change = "rejected"
	ReleaseProposal  Change = "release_proposed"
	ReleaseRejection Change = "release_rejected"
	Release          Change = "released"
)

// Step is one change with its person.
type Step struct {
	Change        Change
	By            wire.Pseudonym
	At            time.Time
	Justification string
}

// Hold keeps the data that the holders have about the persons.
type Hold struct {
	ID    wire.ID
	Area  wire.Area
	State State
	// Case is the reference of the controller, which never leaves K17.
	Case    string
	Persons []wire.Pseudonym
	Holders []string
	// Since is when the second person confirmed it; zero before.
	Since     time.Time
	ReviewDue time.Time
	// Steps has every change, the oldest first.
	Steps []Step
}

// Order is what somebody decides about a hold of an area.
type Order struct {
	Area          wire.Area
	Hold          wire.ID
	Decision      Decision
	By            wire.Pseudonym
	Justification string
}

// move is what a decision does in a state. A second person is another one than who took the last step.
type move struct {
	change Change
	next   State
	second bool
}

var moves = map[State]map[Decision]move{
	Proposed: {
		Confirm: {Confirmation, Active, true},
		Reject:  {Rejection, Rejected, false},
	},
	Active: {
		ProposeRelease: {ReleaseProposal, ReleaseProposed, false},
	},
	ReleaseProposed: {
		ConfirmRelease: {Release, Released, true},
		Reject:         {ReleaseRejection, Active, false},
	},
}

// Propose returns the hold as a proposal that keeps nothing yet. Without a review date it gets the
// standard one.
func (h Hold) Propose(by wire.Pseudonym, now time.Time) (Hold, error) {
	if h.ReviewDue.IsZero() {
		h.ReviewDue = review(now)
	}
	if !h.ReviewDue.After(now) {
		return h, ErrReview
	}
	h.State, h.Steps = Proposed, []Step{{Change: Proposal, By: by, At: now}}
	return h, nil
}

// Decide returns the hold after a decision. Whoever has decided that a hold is still needed has looked at
// it, so the time until the next review starts again.
func (h Hold) Decide(order Order, now time.Time) (Hold, error) {
	next, fits := moves[h.State][order.Decision]
	if !fits {
		return h, ErrState
	}
	if next.second && h.Steps[len(h.Steps)-1].By == order.By {
		return h, ErrSecondPerson
	}
	h.State = next.next
	h.Steps = append(slices.Clone(h.Steps), Step{next.change, order.By, now, order.Justification})
	switch next.change {
	case Confirmation:
		h.Since = now
	case ReleaseRejection:
		h.ReviewDue = review(now)
	}
	return h, nil
}

// Last returns the last change.
func (h Hold) Last() Step { return h.Steps[len(h.Steps)-1] }

// Reviewed reports whether the last change has decided if the hold is still needed.
func (h Hold) Reviewed() bool {
	change := h.Last().Change
	return change == Release || change == ReleaseRejection
}

// review returns when a hold has to be looked at again.
func review(now time.Time) time.Time { return now.AddDate(0, reviewMonths, 0) }
