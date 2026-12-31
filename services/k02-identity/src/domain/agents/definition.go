// Package agents has the rules for the agents of an installation: who answers for one, what it may be
// allowed at most, when it may work, and who sees and changes it (K02 LLD part 5). It reads and writes
// nothing itself; Access, Admissions, Records and Book do that.
package agents

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// State says what can be done with an agent.
type State string

// The states of K02 LLD part 5, 4.
const (
	Draft     State = "draft"
	Active    State = "active"
	Suspended State = "suspended"
	Retired   State = "retired"
)

// Autonomy is how far an agent goes by itself.
type Autonomy string

// The kinds of autonomy (contract k02.identity.v1).
const (
	Assist     Autonomy = "assist"
	Supervised Autonomy = "supervised"
	Unattended Autonomy = "unattended"
)

// levels are the kinds of autonomy, beginning with the lowest. What is not among them, such as a limit
// that nobody has set, is lower than all.
var levels = []Autonomy{Assist, Supervised, Unattended}

// Above reports whether it goes further than a limit.
func (a Autonomy) Above(limit Autonomy) bool {
	return slices.Index(levels, a) > slices.Index(levels, limit)
}

// Lowest returns the lowest of several.
func Lowest(first Autonomy, others ...Autonomy) Autonomy {
	for _, other := range others {
		if first.Above(other) {
			first = other
		}
	}
	return first
}

// Terms are what people decide about an agent (AgentDefinitionNew in the contract).
type Terms struct {
	Name        string         `json:"name"`
	Owner       wire.Pseudonym `json:"owner"`
	Responsible wire.Pseudonym `json:"responsible"`
	Area        wire.Area      `json:"area"`
	// Account is the service account under which an organisational agent acts; all others have none.
	Account    wire.Pseudonym `json:"service_account,omitzero"`
	Ceiling    Autonomy       `json:"autonomy_ceiling"`
	MaxRuntime wire.Duration  `json:"max_runtime"`
	Scopes     []string       `json:"allowed_scopes"`
	// Entry is the agent's entry in the registry; empty as long as it has none.
	Entry wire.ID `json:"admission_ref,omitzero"`
}

// Definition is an agent (AgentDefinition in the contract).
type Definition struct {
	ID wire.Pseudonym `json:"pseudonym"`
	Terms
	State State `json:"state"`
	// Qualification and Oversight say when somebody has to review the agent again. Without Oversight it
	// was never active.
	Qualification wire.Timestamp `json:"qualification_review_due"`
	Oversight     wire.Timestamp `json:"oversight_review_due,omitzero"`
	// RevokedBefore makes older tokens of the agent invalid; zero means none.
	RevokedBefore wire.Timestamp `json:"revoked_before,omitzero"`
	// Revision counts the changes; it is zero before the first one is kept.
	Revision int64 `json:"revision"`
	// Evidence is the entry of the last change.
	Evidence wire.EvidenceRef `json:"evidence"`
}

// answeredBy reports whether somebody answers for the agent.
func (d Definition) answeredBy(person wire.Pseudonym) bool {
	return person == d.Owner || person == d.Responsible
}

// overdue reports whether somebody has missed to review the agent.
func (d Definition) overdue(now time.Time) bool {
	return !now.Before(d.Qualification.Time) || !d.Oversight.IsZero() && !now.Before(d.Oversight.Time)
}

// Standing is an agent with whether the people who answer for it are there.
type Standing struct {
	Definition
	// OwnerActive and ResponsibleActive are about the area of the agent.
	OwnerActive, ResponsibleActive bool
	// AsOf is the time of the database at which all this was true.
	AsOf time.Time
}

// Blocked returns why the agent may not act although its state may be active, by the names of the
// contract (K02 LLD part 5, 3, check 4).
func (s Standing) Blocked() []string {
	reasons := []string{}
	if !s.OwnerActive || !s.ResponsibleActive {
		reasons = append(reasons, "responsible_inactive")
	}
	if s.overdue(s.AsOf) {
		reasons = append(reasons, "review_overdue")
	}
	return reasons
}

// EventKind says what has happened to an agent, by the names of k13.event-types.v1.
type EventKind string

// What can happen.
const (
	WasCreated   EventKind = "created"
	WasChanged   EventKind = "changed"
	WasActivated EventKind = "activated"
	WasSuspended EventKind = "suspended"
	WasRetired   EventKind = "retired"
	WasReviewed  EventKind = "review"
)

// Event is something that has happened to an agent.
type Event struct {
	Kind EventKind
	// Finding is set when somebody has reviewed the agent.
	Finding *Finding
	// Reason says why K02 itself has changed the state.
	Reason string
}

// CutsOff reports whether the tokens of the agent end with it.
func (e Event) CutsOff() bool {
	return e.Kind == WasSuspended || e.Kind == WasRetired
}
