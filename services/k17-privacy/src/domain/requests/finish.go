// The end of a request: nothing is left to do but to prove it (K17 LLD 3.4).

package requests

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// soon is how long a finished request may wait for its proof package, and a destroyed ring for its entry in the
// evidence chain, before people are told. The chain gets a checkpoint every minute (K13 LLD 4.1), and K18 tries again
// as often.
const soon = time.Hour

// Finished says whether only the proof package is missing: every holder has confirmed, the controller has
// decided what was left open, and for an erasure the evidence chain says that the keys are gone.
func (r *Request) Finished() bool {
	return r.State() == Closing && (r.Kind != Erasure || r.Erased != (wire.EvidenceRef{}))
}

// Complete ends a finished request. Whoever calls it has the proof package.
func (r *Request) Complete(now time.Time) { r.end(now) }

// Unproven says whether a finished request waits for its proof package for too long a time.
func (r *Request) Unproven(now time.Time) bool {
	last := r.Opened
	for _, each := range r.Parts {
		last = later(last, each.Confirmed)
	}
	for _, each := range r.Keys {
		last = later(last, each.Asked)
	}
	for _, each := range r.Decisions {
		last = later(last, each.At)
	}
	return r.Finished() && !now.Before(last.Add(soon))
}

// later returns the later one of two times.
func later(one, other time.Time) time.Time {
	if other.After(one) {
		return other
	}
	return one
}
