// What a person gets about their runs when they ask for it (K12 LLD 3.6; RunExport in the contract).

package runs

import (
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Export is one page of what K12 has about a person.
type Export struct {
	// Entries is the number of entries in the personal store, which only the person can open.
	Entries int        `json:"personal_entries"`
	Records []Exported `json:"records"`
	// Next is the last record of the page when there are more.
	Next wire.ID `json:"next,omitzero"`
}

// Exported is a record with the feedback that counts.
type Exported struct {
	Record

	ID       wire.ID        `json:"id"`
	Time     wire.Timestamp `json:"time"`
	Area     wire.Area      `json:"area"`
	Sender   string         `json:"sender"`
	Agent    wire.Pseudonym `json:"agent,omitzero"`
	Feedback *Given         `json:"feedback,omitzero"`
	// Words are those of the person in the feedback, sealed at the place CorrectionOf.
	Words *keys.Sealed `json:"-"`
}

// Given is a feedback with its time.
type Given struct {
	Feedback

	Time wire.Timestamp `json:"time"`
}
