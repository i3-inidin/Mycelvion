// What K01 says by itself, because something has happened in another component. Nobody hands these messages
// over; they follow from events.

package message

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// noticed is how long people can find a notice.
const noticed = 90 * 24 * time.Hour

// Outcome is how a request about the own data has ended (MessageOutcome of k01.api.v1).
type Outcome string

const (
	// Completed means that every component has done its part.
	Completed Outcome = "completed"
	// Rejected means that the controller has refused the request.
	Rejected Outcome = "rejected"
)

// Notice is what K01 says besides what a message is about.
type Notice struct {
	// Severity is that of an incident.
	Severity string `json:"severity,omitzero"`
	// Outcome is that of a data request.
	Outcome Outcome `json:"outcome,omitzero"`
}

// Event is what a notice follows from. A notice has the name of its event, so an event that comes again
// tells nobody anything twice.
type Event struct {
	ID wire.ID
	At time.Time
}

// notice returns the message that an event brings.
func (e Event) notice(kind Kind, sender string, about wire.ID, people ...wire.Pseudonym) *Message {
	return &Message{
		ID: e.ID, Kind: kind, Sender: sender, About: about, Recipients: people, Until: wire.At(e.At.Add(noticed)),
	}
}

// OfRequest tells a person how their request about their own data has ended. It belongs to no area.
func (e Event) OfRequest(request wire.ID, person wire.Pseudonym, outcome Outcome) *Message {
	made := e.notice(DataRequest, "k17", request, person)
	made.Outcome = outcome
	return made
}

// OfIncident tells people of an incident, everybody once.
func (e Event) OfIncident(incident wire.ID, severity string, area wire.Area, people []wire.Pseudonym) *Message {
	everybody := slices.Clone(people)
	slices.Sort(everybody)
	made := e.notice(Incident, "k21", incident, slices.Compact(everybody)...)
	made.Severity, made.Area = severity, area
	return made
}
