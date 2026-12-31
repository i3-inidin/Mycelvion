// Whom K17 asks when: K02 first in an erasure, everybody again who does not answer, and once more those
// whose data a legal hold has kept.

package requests

import (
	"cmp"
	"slices"
	"time"
)

const (
	// quiet is the time between the erasure in K02 and the others. By then every call, task grant and
	// reservation of the person is over.
	quiet = time.Hour
	// repeated is the time after which K17 asks again: the event transport keeps an event for seven days.
	repeated = 6 * 24 * time.Hour
	// late is the time after which holders without a confirmation are a matter for people.
	late = 14 * 24 * time.Hour
	// apart is the least time between two rounds for a holder that sees a legal hold.
	apart = time.Hour
)

// Asking is an event with which K17 asks holders to act.
type Asking struct {
	// Round is the same for all of them. The first one opens the request, every other one resumes it.
	Round int
	// New says that the round begins with this event; otherwise the holders have got it before.
	New     bool
	Holders []string
}

// Ask returns whom K17 has to ask now, and remembers that it has.
func (r *Request) Ask(now time.Time) []Asking {
	from, known := r.others()
	var asked []Asking
	for index := range r.Parts {
		part := &r.Parts[index]
		begins := part.Asked.IsZero()
		if part.State != PartWaiting || begins && !part.First && (!known || now.Before(from)) ||
			!begins && now.Before(part.Asked.Add(repeated)) {
			continue
		}
		if begins {
			part.Round++
		}
		part.Asked = now
		place := slices.IndexFunc(asked, func(each Asking) bool {
			return each.Round == part.Round && each.New == begins
		})
		if place < 0 {
			place, asked = len(asked), append(asked, Asking{Round: part.Round, New: begins})
		}
		asked[place].Holders = append(asked[place].Holders, part.Component)
	}
	slices.SortStableFunc(asked, func(a, b Asking) int { return cmp.Compare(a.Round, b.Round) })
	return asked
}

// others returns from when on K17 can ask the holders that do not come first. It is not known before the
// first ones have confirmed. If a legal hold keeps the person in K02, the others do not wait: what no hold
// keeps is erased in time.
func (r *Request) others() (from time.Time, known bool) {
	for _, each := range r.Parts {
		if !each.First {
			continue
		}
		if each.State == PartWaiting {
			return time.Time{}, false
		}
		at := each.Confirmed
		if each.State != PartRefused {
			at = at.Add(quiet)
		}
		if at.After(from) {
			from = at
		}
	}
	return from, true
}

// Release lets the holders go on whose data no legal hold keeps any more, and their rings. It says whether
// there are any. A holder that sees a hold which K17 does not know is asked once an hour and not all the
// time.
func (r *Request) Release(held []string, now time.Time) bool {
	released := false
	for index := range r.Parts {
		part := &r.Parts[index]
		if part.State != PartRefused || slices.Contains(held, part.Component) || now.Before(part.Asked.Add(apart)) {
			continue
		}
		part.again()
		released = true
	}
	return r.releaseKeys(held, now) || released
}

// Missing returns whom the request waits for: the holders that K17 has asked and that have not confirmed,
// or K18 when all of them have and keys are left.
func (r *Request) Missing() []string {
	var missing []string
	for _, each := range r.Parts {
		if each.State == PartWaiting && !each.Asked.IsZero() {
			missing = append(missing, each.Component)
		}
	}
	if r.confirmed() && r.left() {
		missing = append(missing, KeyService)
	}
	return missing
}

// Owed says whether the person still waits for something that the deadline demands. What a legal hold keeps
// is not part of it: everything else has been answered, and the person has been told that this is kept.
func (r *Request) Owed() bool {
	switch r.State() {
	case Rejected, Complete, KeptByLegalHold:
		return false
	}
	return true
}

// Delay returns who is missing for too long. It does so once for each request.
func (r *Request) Delay(now time.Time) []string {
	if !r.Delayed.IsZero() || now.Before(r.Opened.Add(late)) {
		return nil
	}
	missing := r.Missing()
	if len(missing) > 0 {
		r.Delayed = now
	}
	return missing
}
