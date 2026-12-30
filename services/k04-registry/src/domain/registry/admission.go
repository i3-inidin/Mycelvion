// Admissions: which version of an entry may run in which area, within which limits, until when, and
// who decided that (K04 LLD 2 and 3).

package registry

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

// AdmissionState says where an admission is in its life. Only an admitted one lets anything run.
type AdmissionState string

// The states of an admission.
const (
	Proposed     AdmissionState = "proposed"
	Admitted     AdmissionState = "admitted"
	Suspended    AdmissionState = "suspended"
	Revalidation AdmissionState = "revalidation"
	Expired      AdmissionState = "expired"
	Revoked      AdmissionState = "revoked"
	Rejected     AdmissionState = "rejected"
	Superseded   AdmissionState = "superseded"
)

// The events of an admission are its new states. Two of them have a name of their own when somebody does
// not decide about a request.
const (
	Restored  Event = "restored"
	Inherited Event = "inherited"
)

// Admission is one of them (Admission in the contract). An admission that is admitted, suspended or in
// revalidation is in force: it is the one that counts for its entry and area.
type Admission struct {
	// About is the entry that it is about; Author and Origin are those of the version.
	About  Entry          `json:"-"`
	Author wire.Pseudonym `json:"-"`
	Origin Origin         `json:"-"`

	ID            wire.ID        `json:"id"`
	Entry         wire.ID        `json:"entry"`
	Number        Number         `json:"version"`
	Area          wire.Area      `json:"area"`
	Limits        limits.Limits  `json:"limits"`
	Until         Day            `json:"valid_until"`
	State         AdmissionState `json:"state"`
	Hash          wire.Hash      `json:"manifest_hash"`
	RequestedBy   wire.Pseudonym `json:"requested_by"`
	Requested     wire.Timestamp `json:"requested"`
	Reviewer      wire.Pseudonym `json:"reviewer,omitzero"`
	Decided       wire.Timestamp `json:"decided,omitzero"`
	InheritedFrom wire.ID        `json:"inherited_from,omitzero"`
	Reason        string         `json:"reason,omitzero"`
	Incident      wire.ID        `json:"incident,omitzero"`
	// Revalidation is nil until K08 has tested what an incident blocks.
	Revalidation *Retest          `json:"revalidation,omitzero"`
	Changed      wire.Timestamp   `json:"changed"`
	Evidence     wire.EvidenceRef `json:"evidence,omitzero"`
}

// inForce says whether an admission counts for its entry and area.
func (a Admission) inForce() bool {
	return a.State == Admitted || a.State == Suspended || a.State == Revalidation
}

// runsHere says whether the platform runs sessions of what is admitted.
func (a Admission) runsHere() bool {
	return a.About.Kind == Agent && a.Origin != External
}

// becomes returns the admission in another state. An incident belongs to one change only, and so does what
// K08 has found because of it.
func (a Admission) becomes(state AdmissionState, reason string) Admission {
	a.State, a.Reason, a.Incident, a.Revalidation, a.Changed = state, reason, "", nil, wire.Now()
	return a
}

// NewAdmission is what somebody asks for (AdmissionNew in the contract).
type NewAdmission struct {
	Entry  wire.ID       `json:"entry"`
	Number Number        `json:"version"`
	Area   wire.Area     `json:"area"`
	Limits limits.Limits `json:"limits"`
	Until  Day           `json:"valid_until"`
}

// Decision is what a reviewer says (AdmissionDecision in the contract).
type Decision struct {
	Verdict string        `json:"decision"`
	Limits  limits.Limits `json:"limits"`
	Until   Day           `json:"valid_until"`
	Reason  string        `json:"reason"`
}

// reject is the verdict that is not an admission.
const reject = "reject"

// AdmissionFilter chooses admissions for a list. What is empty lets everything through.
type AdmissionFilter struct {
	Area  wire.Area
	Entry wire.ID
	State AdmissionState
	// After is the last admission of the page before.
	After wire.ID
	Limit int
}

// The longest time for which something is admitted, in months. Nobody admits high risk for longer
// than the shorter one.
const (
	longest     = 12
	longestHigh = 6
)

// lastDay returns the last day of an admission that begins today: the wanted one, or the latest
// possible.
func lastDay(risk Risk, today, wanted Day) (Day, error) {
	months := longest
	if risk == High {
		months = longestHigh
	}
	latest := today.plus(months)
	switch {
	case wanted.IsZero():
		return latest, nil
	case wanted.After(latest):
		return Day{}, refuse(InvalidLimits, "valid_until: the latest possible day is "+latest.String())
	case today.After(wanted):
		return Day{}, refuse(InvalidLimits, "valid_until: this day is over")
	}
	return wanted, nil
}
