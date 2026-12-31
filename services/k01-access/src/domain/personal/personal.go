// Package personal has what K01 keeps about a person, in the form in which they get it when they ask for
// it (K01 LLD 5.2). It reads and writes nothing itself.
package personal

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/message"
)

// What says what a record is.
type What string

const (
	// Session is that somebody is signed in to the web application.
	Session What = "session"
	// Message is something that K01 has told them, or that waits for them.
	Message What = "message"
)

// Record is something that K01 has about a person (PersonalRecord of k01.internal.v1).
type Record struct {
	// ID is what K02 calls the session, or the sender the message.
	ID   wire.ID `json:"id"`
	What What    `json:"record"`
	// Time is when the person has proved at the IDM who they are, or since when the message is there.
	Time wire.Timestamp `json:"time"`
	// Area is where the person works, or where the message belongs. Areas are all areas of a session.
	Area  wire.Area   `json:"area,omitzero"`
	Areas []wire.Area `json:"areas,omitempty"`
	// Connection is the one to the IDM that the sign-in of a session named, if it named one.
	Connection string `json:"connection,omitzero"`
	// Used is when K01 asked K02 for the last token of a session, which is with the last request or up to a
	// tenth of the time before that the session may rest. Until is when it or the message ends at the latest.
	Used  wire.Timestamp `json:"used,omitzero"`
	Until wire.Timestamp `json:"until,omitzero"`

	// All that follows is about messages.
	message.Content
	message.Notice

	Kind      message.Kind   `json:"kind,omitzero"`
	Workflow  string         `json:"workflow,omitzero"`
	About     wire.ID        `json:"about,omitzero"`
	Delivered wire.Timestamp `json:"delivered,omitzero"`
	Seen      wire.Timestamp `json:"seen,omitzero"`
}

// Page is a part of what K01 has about a person, the oldest first. Next is set when there is more.
type Page struct {
	Records []Record `json:"records"`
	Next    wire.ID  `json:"next,omitzero"`
}
