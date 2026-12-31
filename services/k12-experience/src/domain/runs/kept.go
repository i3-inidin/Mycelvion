// What K12 keeps of a run and of the feedback about it.

package runs

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/people"
)

// Sent is what recognises a repeat: the key that came with a request, and a keyed hash over everything
// that the request says and who is behind it.
type Sent struct {
	Request string
	Content []byte
	// Evidence is the entry about the first one, which a repeat gets as well.
	Evidence wire.EvidenceRef
}

// Kept is a record as K12 keeps it.
type Kept struct {
	Record
	Sent

	ID        wire.ID
	Recorded  time.Time
	Sender    string
	Period    people.Period
	Principal people.Hash
	// Personal says that a person is behind the run, and not a service account.
	Personal bool
	Agent    wire.Pseudonym
}

// Holder is somebody behind run records, a person or a service account. The pseudonym is sealed.
type Holder struct {
	Period    people.Period
	Hash      people.Hash
	Pseudonym keys.Sealed
}

// Feedback is what a person says about the result of their run, in the form of the contract.
type Feedback struct {
	Class       string    `json:"class"`
	Answer      wire.ID   `json:"answer,omitzero"`
	Correction  string    `json:"correction,omitzero"`
	EntriesUsed []wire.ID `json:"entries_used,omitzero"`
}

// Rating is a feedback as K12 keeps it. The words of the person are only in the sealed correction.
type Rating struct {
	Sent

	Given       time.Time
	Class       string
	Answer      wire.ID
	Correction  *keys.Sealed
	EntriesUsed []wire.ID
}

// CorrectionOf names the place where the words of a person about a record are sealed.
func CorrectionOf(record wire.ID) string {
	return "feedback/" + string(record)
}
