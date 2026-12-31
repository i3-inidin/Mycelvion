// Changes as the evidence chain has them, and the state that they lead to.

package switches

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// State says whether a feature may be used in an area.
type State string

// The states of a switch.
const (
	On  State = "on"
	Off State = "off"
)

// Kind is what happened to a feature (field change of k18.feature).
type Kind string

// The kinds that change something in the installation, and the steps before an activation.
const (
	Added       Kind = "added"
	Activated   Kind = "activated"
	Deactivated Kind = "deactivated"

	Prepared            Kind = "prepared"
	Refused             Kind = "refused"
	SecondPersonWaiting Kind = "second_person_waiting"
)

// changes reports whether an entry of this kind changes the state. All others only tell what somebody
// has prepared or was refused.
func (k Kind) changes() bool {
	return k == Added || k == Activated || k == Deactivated
}

// State returns the state of a feature after a change of this kind.
func (k Kind) State() State {
	if k == Activated {
		return On
	}
	return Off
}

// Entry has the fields of an entry k18.feature in the evidence chain.
type Entry struct {
	Feature string `json:"feature"`
	// Areas is empty for a feature that a release adds, which is off in every area.
	Areas []wire.Area `json:"areas,omitzero"`
	Kind  Kind        `json:"change"`
	// Refusal is why a step does not count.
	Refusal Refusal `json:"refusal,omitzero"`
	// StateVersion is the number of the change in the installation.
	StateVersion     int64     `json:"state_version,omitzero"`
	CatalogueVersion string    `json:"catalogue_version,omitzero"`
	WarningHash      wire.Hash `json:"warning_hash,omitzero"`
	ReasonHash       wire.Hash `json:"reason_hash,omitzero"`
	Jurisdictions    []string  `json:"jurisdictions,omitzero"`
	// SecondPerson says that the activation needs the confirmation of a second person.
	SecondPerson bool `json:"second_person,omitzero"`
}

// Decision says who has decided a change and why. It is empty when nobody has, and when K18 knows a
// change only from the evidence chain.
type Decision struct {
	Person wire.Pseudonym
	// Second is the person who has confirmed the decision of the first.
	Second wire.Pseudonym
	Reason Text
}

// Change is a change with its proof.
type Change struct {
	Entry
	Decision

	Evidence wire.EvidenceRef
	Time     wire.Timestamp
}

// changed has the areas in which some features were changed. A feature that a release has added was changed in
// every area, which has an empty name here.
type changed map[string]map[wire.Area]bool

// add notes a change.
func (c changed) add(change Change) {
	if c[change.Feature] == nil {
		c[change.Feature] = map[wire.Area]bool{}
	}
	if change.Kind == Added {
		c[change.Feature][""] = true
	}
	for _, area := range change.Areas {
		c[change.Feature][area] = true
	}
}

// has reports whether a feature was changed in an area.
func (c changed) has(feature string, area wire.Area) bool {
	return c[feature][area] || c[feature][""]
}

// Switch is the state of a feature in one area.
type Switch struct {
	Feature string    `json:"feature"`
	Area    wire.Area `json:"area"`
	State   State     `json:"state"`
}

// Snapshot is the state of some features at one moment. An area that is not there is off.
type Snapshot struct {
	// Version is the number of the newest change in the installation, whatever it was about.
	Version  int64
	Switches []Switch
}
