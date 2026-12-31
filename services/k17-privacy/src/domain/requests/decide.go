// What the controller decides: about the part that a holder has left open, or to refuse the request
// (K17 LLD 3.3).

package requests

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	// ErrPart is returned for a component that has no part in the request.
	ErrPart = errors.New("the component has no part in the request")
	// ErrState is returned for a decision that the state of the request does not allow.
	ErrState = errors.New("the state of the request does not allow this")
)

// eraser is the only holder that erases single objects for K17 (contract k09.retrieval.v1, erase).
const eraser = "k09"

// Verdict is the kind of a decision.
type Verdict string

// The decisions of the contract.
const (
	Settle Verdict = "settle"
	Reject Verdict = "reject"
)

// Decision is what a data protection officer has decided. The person concerned can read it. Who has
// decided is in the evidence chain.
type Decision struct {
	Verdict Verdict
	// Holder is the one whose part is settled.
	Holder string
	// Erase are the objects of the holder that are erased. All others stay.
	Erase         []wire.ID
	Justification string
	At            time.Time
}

// Decide carries out a decision. Whoever calls it has the objects erased before it is kept.
func (r *Request) Decide(decision Decision, now time.Time) error {
	decision.At = now
	var err error
	if decision.Verdict == Settle {
		err = r.settle(decision)
	} else {
		err = r.reject(decision)
	}
	if err == nil {
		r.Decisions = append(r.Decisions, decision)
	}
	return err
}

// settle closes the part of a holder that has left something open.
func (r *Request) settle(decision Decision) error {
	if decision.Holder == "" {
		return fmt.Errorf("%w: a settlement names the holder", ErrUnfit)
	}
	part := r.Part(decision.Holder)
	if part == nil {
		return ErrPart
	}
	if !r.Ended.IsZero() || part.State != PartPartial {
		return ErrState
	}
	if len(decision.Erase) > 0 && (r.Kind != Erasure || decision.Holder != eraser) {
		return fmt.Errorf("%w: only in an erasure, and only at %s, single objects are erased", ErrUnfit, eraser)
	}
	for _, each := range decision.Erase {
		if !slices.Contains(part.Said.Objects, each) {
			return fmt.Errorf("%w: %s is no object that the holder has left open", ErrUnfit, each)
		}
	}
	part.State = PartSettled
	return nil
}

// reject ends a request that still waits for somebody. What holders have done stays done.
func (r *Request) reject(decision Decision) error {
	if decision.Holder != "" || len(decision.Erase) > 0 {
		return fmt.Errorf("%w: a request is refused as a whole", ErrUnfit)
	}
	if !r.Ended.IsZero() || r.State() == Closing {
		return ErrState
	}
	r.end(decision.At)
	r.Refused = true
	return nil
}

// end closes the request. The note has done its work.
func (r *Request) end(now time.Time) { r.Ended, r.Note = now, "" }
