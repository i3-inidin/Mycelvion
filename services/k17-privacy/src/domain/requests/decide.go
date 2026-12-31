// What the controller decides: about the part that a holder has left open, or to refuse the request
// (K17 LLD 3.3).

package requests

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

var (
	// ErrPart is returned for a component that has no part in the request.
	ErrPart = errors.New("the component has no part in the request")
	// ErrState is returned for a decision that the state of the request does not allow.
	ErrState = errors.New("the state of the request does not allow this")
	// ErrHeld is returned for a decision that would erase what a legal hold keeps.
	ErrHeld = errors.New("a legal hold keeps")
)

// Eraser is the only holder that erases single objects for K17 (contract k09.retrieval.v1, erase). So far it
// lists none, because it cannot look for a person in objects of others (K09 LLD 3.7).
const Eraser = "k09"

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
	// Erase are the objects of the holder that are erased, sorted and each once. All others stay.
	Erase         []wire.ID
	Justification string
	At            time.Time
}

// Decide carries out a decision. Whoever calls it proves it first and has the objects erased then.
func (r *Request) Decide(decision Decision, now time.Time) error {
	decision.At = now
	decision.Erase = slices.Compact(slices.Sorted(slices.Values(decision.Erase)))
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
	if len(decision.Erase) > 0 && (r.Kind != Erasure || decision.Holder != Eraser) {
		return fmt.Errorf("%w: only in an erasure, and only at %s, single objects are erased", ErrUnfit, Eraser)
	}
	for _, each := range decision.Erase {
		if !slices.Contains(part.Said.Objects, each) {
			return fmt.Errorf("%w: %s is no object that the holder has left open", ErrUnfit, each)
		}
	}
	part.State = PartSettled
	return nil
}

// Concerned returns everybody whose legal hold could keep an object that a decision erases. Belongings has the
// people to whom something belongs that goes with an object. The objects mention the person of the request, so
// a hold on this person keeps them as well.
func (r *Request) Concerned(belongings map[wire.ID][]wire.Pseudonym) []wire.Pseudonym {
	all := []wire.Pseudonym{r.Subject}
	for _, persons := range belongings {
		all = append(all, persons...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Free returns ErrHeld if a legal hold keeps an object of the last decision. Held are those of Concerned whom
// a hold names. The error names the objects and nobody: whoever decides does not have to know of holds.
func (r *Request) Free(belongings map[wire.ID][]wire.Pseudonym, held []wire.Pseudonym) error {
	named := func(person wire.Pseudonym) bool { return slices.Contains(held, person) }
	var kept []string
	for _, object := range r.Decisions[len(r.Decisions)-1].Erase {
		if persons, there := belongings[object]; there && (named(r.Subject) || slices.ContainsFunc(persons, named)) {
			kept = append(kept, string(object))
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return fmt.Errorf("%w %s", ErrHeld, strings.Join(kept, ", "))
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

// Refuse ends a request that the controller has refused by the evidence chain, whatever state it came back in from a
// backup (K17 LLD 3.6). The words of the decision are lost, because the chain never had them.
func (r *Request) Refuse(at time.Time, entry wire.EvidenceRef) {
	r.end(at)
	r.Refused = true
	r.Decisions = append(r.Decisions, Decision{Verdict: Reject, At: at})
	r.Entries = append(r.Entries, entry)
}

// end closes the request. The note has done its work.
func (r *Request) end(now time.Time) { r.Ended, r.Note = now, "" }
