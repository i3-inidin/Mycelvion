// Package personal has what K01 keeps about a person, in the form in which they get it when they ask for
// it (K01 LLD 5.2). It reads and writes nothing itself.
package personal

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// What says what a record is.
type What string

// Session is that somebody is signed in to the web application.
const Session What = "session"

// Record is something that K01 has about a person (PersonalRecord of k01.internal.v1).
type Record struct {
	// ID is what K02 calls the session.
	ID   wire.ID `json:"id"`
	What What    `json:"record"`
	// Time is when the person has proved at the IDM who they are.
	Time wire.Timestamp `json:"time"`
	// Area is where the person works, and Areas are all of theirs.
	Area  wire.Area   `json:"area,omitzero"`
	Areas []wire.Area `json:"areas,omitempty"`
	// Used is the time of the last request, Until when the session ends at the latest.
	Used  wire.Timestamp `json:"used,omitzero"`
	Until wire.Timestamp `json:"until,omitzero"`
}

// Page is a part of what K01 has about a person, the oldest first. Next is set when there is more.
type Page struct {
	Records []Record `json:"records"`
	Next    wire.ID  `json:"next,omitzero"`
}
