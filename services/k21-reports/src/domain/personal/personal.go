// Package personal has what K21 keeps about people: who reported something and in which words, who wrote
// a note on an incident, and who answers for an agent or a tool (K21 LLD 2.5). It reads and writes nothing
// itself.
package personal

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// What says what a record is.
type What string

// What can name a person. An obligation does so only when it follows from no incident.
const (
	Report     What = "report"
	Incident   What = "incident"
	Obligation What = "obligation"
)

// Record is something that names a person, as this person gets it: it does not say who else is named there.
type Record struct {
	ID   wire.ID      `json:"id"`
	What What         `json:"record"`
	Kind signals.Kind `json:"kind"`
	signals.Subject
	// Time is when the person reported it, or when the incident was opened.
	Time wire.Timestamp `json:"time,omitzero"`
	// Incident is the one to which a report has led.
	Incident wire.ID `json:"incident,omitzero"`
	// Run and Description are what the person said in the report.
	Run         wire.ID `json:"run,omitzero"`
	Description string  `json:"description,omitzero"`
	// Owner says that the person answers for the incident.
	Owner bool `json:"owner,omitzero"`
	// Note is what the person wrote on the incident.
	Note  string         `json:"note,omitzero"`
	State string         `json:"state,omitzero"`
	Due   wire.Timestamp `json:"due,omitzero"`
}

// Page is a part of what names a person, the oldest first. Next is set when there is more.
type Page struct {
	Records []Record `json:"records"`
	Next    wire.ID  `json:"next,omitzero"`
}

// Erased is what does not name a person any more.
type Erased struct {
	// Reports have lost their words and who wrote them, and the incidents of Notes a note.
	Reports, Notes []wire.ID
	// Incidents and Obligations are those that the person has answered for.
	Incidents, Obligations []wire.ID
	// Answers says that answers to requests of the person went too, which were kept for a repeat.
	Answers bool
}

// Nothing reports whether nothing has named the person.
func (e Erased) Nothing() bool {
	return len(e.Reports)+len(e.Notes)+len(e.Incidents)+len(e.Obligations) == 0 && !e.Answers
}
