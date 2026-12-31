// Package obligations has what has to be done until a day, and says when it has not been done (K21 LLD
// 2.3). It reads and writes nothing itself.
package obligations

import (
	"cmp"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// Kind says what has to be done.
type Kind string

// The kinds of obligations.
const (
	AcknowledgeIncident Kind = "acknowledge_incident"
	ResolveExecution    Kind = "resolve_execution"
	ReassignAgent       Kind = "reassign_agent"
	RenewAdmission      Kind = "renew_admission"
	ConfirmRevalidation Kind = "confirm_revalidation"
	ReviewLegalHold     Kind = "review_legal_hold"
)

// State says where an obligation stands.
type State string

// The states of an obligation. What was missed stays missed, also when somebody does it later.
const (
	Open   State = "open"
	Met    State = "met"
	Missed State = "missed"
)

// Obligation is something that those who answer for an agent or a tool have to do until a day.
type Obligation struct {
	ID   wire.ID `json:"id"`
	Kind Kind    `json:"kind"`
	// Reference is what it is about: an incident, an execution, an agent, an entry of the registry or a
	// legal hold.
	Reference string         `json:"reference"`
	Agent     wire.Pseudonym `json:"agent,omitzero"`
	Tool      string         `json:"tool,omitzero"`
	Area      wire.Area      `json:"area,omitzero"`
	Incident  wire.ID        `json:"incident,omitzero"`
	// Owners are those of the incident, or of the entry in the registry.
	Owners []wire.Pseudonym `json:"owners"`
	State  State            `json:"state"`
	Due    wire.Timestamp   `json:"due"`
}

// Deadlines says how long people have for something.
type Deadlines struct {
	// Acknowledge has no entry for a severity whose incidents nobody has to acknowledge.
	Acknowledge map[rules.Severity]time.Duration
	// ResolveExecution begins with an execution without a certain outcome.
	ResolveExecution time.Duration
	// ConfirmRevalidation begins with a passed revalidation.
	ConfirmRevalidation time.Duration
	// ReviewLegalHold begins with the review date of a legal hold.
	ReviewLegalHold time.Duration
}

// about returns an obligation that follows from an incident.
func about(incident incidents.Incident, kind Kind, reference string, due time.Time) Obligation {
	return Obligation{
		ID: wire.NewID(), Kind: kind, Reference: reference, Incident: incident.ID, State: Open, Due: wire.At(due),
	}
}

// Follow returns what somebody has to do because of a signal: acknowledge its incident, if that has opened
// or become more severe, and what the signal itself asks for. Incidents about something that K21 could not
// do, or that people have not done, ask for nothing more.
func (d Deadlines) Follow(
	incident incidents.Incident, signal signals.Signal, severer bool, now time.Time,
) []Obligation {
	if incident.Kind == signals.ObligationMissed || incident.Kind == signals.ConsequenceFailed {
		return nil
	}
	var made []Obligation
	if limit, set := d.Acknowledge[incident.Severity]; set && severer && incident.State == incidents.Open {
		made = append(made, about(incident, AcknowledgeIncident, string(incident.ID), now.Add(limit)))
	}
	switch {
	case signal.Kind == signals.ExecutionUnresolved && signal.Reference != "":
		due := signal.Time.Add(d.ResolveExecution)
		made = append(made, about(incident, ResolveExecution, signal.Reference, due))
	case signal.Kind == signals.AgentOrphaned && signal.Agent != "" && !signal.Due.IsZero():
		made = append(made, about(incident, ReassignAgent, string(signal.Agent), signal.Due.Time))
	}
	return made
}

// Confirm returns the obligation to let an agent run again that has passed its tests.
func (d Deadlines) Confirm(incident incidents.Incident, entry wire.ID, passed time.Time) Obligation {
	return about(incident, ConfirmRevalidation, string(entry), passed.Add(d.ConfirmRevalidation))
}

// Renew returns the obligation of the people of an entry to renew its admission. It follows from no
// incident.
func Renew(entry wire.ID, people incidents.Answerable, ends time.Time) Obligation {
	return Obligation{
		ID: wire.NewID(), Kind: RenewAdmission, Reference: string(entry), Area: people.Area,
		Owners: people.People, State: Open, Due: wire.At(ends),
	}
}

// Review returns the obligation to decide whether a legal hold is still needed. Only K17 knows who may do
// that, so it is a matter of operations in the area of the hold. It follows from no incident.
func (d Deadlines) Review(hold wire.ID, area wire.Area, due time.Time) Obligation {
	return Obligation{
		ID: wire.NewID(), Kind: ReviewLegalHold, Reference: string(hold), Area: area,
		Owners: []wire.Pseudonym{}, State: Open, Due: wire.At(due.Add(d.ReviewLegalHold)),
	}
}

// Late returns the signal that nobody has done something in time.
func (o Obligation) Late(now time.Time) signals.Signal {
	return signals.Signal{
		ID: wire.NewID(), Source: signals.Own, Kind: signals.ObligationMissed, Time: wire.At(now),
		Subject: signals.Subject{
			Agent: o.Agent, Tool: o.Tool, Area: o.Area, Reference: cmp.Or(string(o.Incident), o.Reference),
		},
		Codes: []string{string(o.Kind)}, Evidence: []wire.EvidenceRef{},
	}
}
