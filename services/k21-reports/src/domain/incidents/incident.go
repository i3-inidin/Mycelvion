// Package incidents has what becomes of signals: incidents with their severity, their consequences and
// those who answer for them (K21 LLD 2). It reads and writes nothing itself.
package incidents

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	// Purpose is that of everything K21 does on its own account (contract k03.catalogues.v1).
	Purpose = "system.incidents"
	// MostOwners is the number of people that an incident can name.
	MostOwners = 20
)

// State says where an incident stands.
type State string

// The states of an incident.
const (
	Open         State = "open"
	Acknowledged State = "acknowledged"
	Revalidating State = "revalidating"
	Closed       State = "closed"
)

// Resolution says why somebody closed an incident.
type Resolution string

// The resolutions.
const (
	Fixed         Resolution = "fixed"
	FalsePositive Resolution = "false_positive"
	AcceptedRisk  Resolution = "accepted_risk"
)

// Progress says where a consequence stands.
type Progress string

// The progress of a consequence. Done means that it is in force. Failed means that it could not be
// carried out; it is never shown as done.
const (
	Requested Progress = "requested"
	Done      Progress = "done"
	Failed    Progress = "failed"
	Ended     Progress = "ended"
)

// Taken is one consequence of an incident.
type Taken struct {
	ID          wire.ID           `json:"id"`
	Consequence rules.Consequence `json:"consequence"`
	State       Progress          `json:"state"`
	// Rule is empty when a person asked for it.
	Rule string `json:"rule,omitzero"`
	// Scope and Target say what is halted or revalidated.
	Scope  signals.Part `json:"scope,omitzero"`
	Target string       `json:"target,omitzero"`
	// Entry is that of a revalidated agent in the registry. It is empty until K04 has been asked.
	Entry wire.ID `json:"entry,omitzero"`
	Halt  wire.ID `json:"halt,omitzero"`
	// Code is the error with which it failed the last time.
	Code     string         `json:"code,omitzero"`
	Attempts int            `json:"attempts,omitzero"`
	Created  wire.Timestamp `json:"created"`
	Changed  wire.Timestamp `json:"changed,omitzero"`
}

// same reports whether two consequences do the same.
func (t Taken) same(other Taken) bool {
	return t.Consequence == other.Consequence && t.Scope == other.Scope && t.Target == other.Target
}

// Incident is a group of signals of one kind about one agent, tool, action type or part of the platform.
type Incident struct {
	ID       wire.ID        `json:"id"`
	Kind     signals.Kind   `json:"kind"`
	Severity rules.Severity `json:"severity"`
	signals.Subject
	State        State   `json:"state"`
	Signals      int     `json:"signals"`
	Consequences []Taken `json:"consequences"`
	// Watching names the shadow rules that would have applied.
	Watching []string `json:"watching,omitzero"`
	// Owners answer for the agent or the tool. OwnersUnknown says that K02 or K04 could not say yet
	// who they are.
	Owners        []wire.Pseudonym  `json:"owners"`
	OwnersUnknown bool              `json:"owners_unknown,omitzero"`
	Opened        wire.Timestamp    `json:"opened"`
	LastSignal    wire.Timestamp    `json:"last_signal"`
	Acknowledged  wire.Timestamp    `json:"acknowledged,omitzero"`
	Closed        wire.Timestamp    `json:"closed,omitzero"`
	Resolution    Resolution        `json:"resolution,omitzero"`
	Note          string            `json:"note,omitzero"`
	Evidence      *wire.EvidenceRef `json:"evidence,omitzero"`
}

// Answerable says who answers for what a signal is about.
type Answerable struct {
	People []wire.Pseudonym
	Area   wire.Area
	// Unknown is set when K02 or K04 could not say. Nobody at all is not unknown: then operations
	// answers for it.
	Unknown bool
}

// Takes reports whether a further signal of the same group belongs to the incident: until somebody has
// closed it, and as long as its last signal is not older than the grouping window.
func (i *Incident) Takes(signal signals.Signal, window time.Duration) bool {
	return i != nil && i.State != Closed && !i.LastSignal.Before(signal.Time.Add(-window))
}

// ForOperations reports whether operations has to know of the incident besides those who answer for
// it: it is critical, or an agent has nobody any more, or there is nobody to tell, or there can be more
// people than the incident names.
func (i Incident) ForOperations() bool {
	return i.Severity == rules.Critical || i.OwnersUnknown || len(i.Owners) == 0 || len(i.Owners) == MostOwners ||
		i.Kind == signals.AgentOrphaned || i.Kind == signals.AgentGraceEnded
}

// has returns whether the incident has a consequence that a condition is true for.
func (i Incident) has(condition func(Taken) bool) bool {
	return slices.ContainsFunc(i.Consequences, condition)
}
