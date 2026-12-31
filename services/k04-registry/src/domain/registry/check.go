// The question of a component before it lets something run: is it admitted in an area, and within which
// limits (K04 LLD 3.1).

package registry

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

// None answers for something that nobody ever proposed for the area. No admission has this state.
const None AdmissionState = "none"

// usable bounds how long others may go on with an answer.
const usable = time.Minute

// Question asks about something by the name under which others use it (K04 LLD 2.3).
type Question struct {
	Kind    Kind
	Subject string
	Area    wire.Area
	// Number is nil when the question is about whatever version is in force.
	Number *Number
}

// Check is the answer (AdmissionCheck in the contract). It has limits only when something is admitted.
type Check struct {
	Admitted  bool           `json:"admitted"`
	State     AdmissionState `json:"state"`
	Entry     wire.ID        `json:"entry,omitzero"`
	Admission wire.ID        `json:"admission,omitzero"`
	Number    *Number        `json:"version,omitzero"`
	Origin    Origin         `json:"origin,omitzero"`
	Hash      wire.Hash      `json:"manifest_hash,omitzero"`
	Risk      Risk           `json:"risk_class,omitzero"`
	Limits    *limits.Limits `json:"limits,omitzero"`
	// MaxAge is the number of seconds for which others may go on with the answer.
	MaxAge int `json:"max_age"`
}

// Match is an admission that a question can be about, as it is written down.
type Match struct {
	Check

	// Area is that of the entry.
	Area  wire.Area
	Until Day
}

// Check says whether something may run now. That nobody knows it is an answer as well.
func (r *Registry) Check(ctx context.Context, asked Question) (Check, error) {
	found, err := r.records.Matches(ctx, asked)
	if err != nil {
		return Check{}, err
	}
	return answer(found, time.Now()), nil
}

// answer returns what holds at a time. The first match counts, unless another one counts more.
func answer(matches []Match, now time.Time) Check {
	best := Match{Check: Check{State: None}}
	for index, match := range matches {
		match.State = match.State.at(now, match.Until)
		if index == 0 || match.countsMoreThan(best) {
			best = match
		}
	}
	best.MaxAge = int(usable.Seconds())
	if best.State != Admitted {
		best.Limits = nil
		return best.Check
	}
	best.Admitted = true
	best.MaxAge = min(best.MaxAge, int(best.Until.End().Sub(now).Seconds()))
	return best.Check
}

// countsMoreThan compares two admissions of the same subject in the same area. Both can be in force: one
// for the entry of the area, one for that of the installation. What is taken away from one of them is
// taken away; otherwise the entry of the area counts.
func (m Match) countsMoreThan(other Match) bool {
	if mine, others := m.State.weight(), other.State.weight(); mine != others {
		return mine > others
	}
	return m.State == Admitted && other.Area == Installation
}

// weight orders the states by how much they count.
func (s AdmissionState) weight() int {
	switch s {
	case Suspended, Revalidation:
		return 2
	case Admitted:
		return 1
	}
	return 0
}

// at returns the state at a time. An admission whose last day is over has expired, whether or not that is
// written down already.
func (s AdmissionState) at(now time.Time, until Day) AdmissionState {
	switch s {
	case Proposed, Admitted, Suspended, Revalidation:
		if !now.Before(until.End()) {
			return Expired
		}
	}
	return s
}
