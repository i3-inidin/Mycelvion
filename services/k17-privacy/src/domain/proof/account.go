// What the package says about the request itself. It has nothing that somebody has written, and nobody but
// the person concerned, by their pseudonym.

package proof

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// afterRestore says what becomes of an erasure when a backup from before it is put back (K17 LLD 3.6), and what
// the installation then cannot know.
const afterRestore = "A backup from before this erasure can have data of the person until it expires. If one is " +
	"put back, the components erase again what they have confirmed for this request. An installation that has " +
	"lost the request as well does not know of it any more; then this package shows that the erasure was carried " +
	"out and has to be carried out again. A key with nothing_held is one of which the key service knew nothing. " +
	"If a restore of it had lost the key before, a later backup can bring the key back."

// account is the request as the package has it.
type account struct {
	ID       wire.ID        `json:"id"`
	Kind     requests.Kind  `json:"kind"`
	Subject  wire.Pseudonym `json:"subject"`
	OnBehalf bool           `json:"on_behalf"`
	Area     wire.Area      `json:"area"`
	Opened   wire.Timestamp `json:"opened"`
	Due      wire.Timestamp `json:"due"`
	Delayed  bool           `json:"delayed"`
	Holders  []part         `json:"holders"`
	NotAsked []unasked      `json:"not_asked"`
	Keys     []key          `json:"keys,omitempty"`
	// Decisions are those of the controller, without the words.
	Decisions []decision `json:"decisions,omitempty"`
	// Evidence are all entries of K17 about the request, and WithoutProof those among them that the evidence
	// in this package does not have.
	Evidence     []wire.EvidenceRef `json:"evidence"`
	WithoutProof []wire.EvidenceRef `json:"without_proof,omitempty"`
	// AfterRestore is only there for an erasure.
	AfterRestore string `json:"after_restore,omitzero"`
}

// part is what a holder has confirmed.
type part struct {
	Component string             `json:"component"`
	State     requests.PartState `json:"state"`
	Round     int                `json:"round"`
	Confirmed wire.Timestamp     `json:"confirmed"`
	// Entry is that of K17 about the confirmation. Evidence and Certificates are what the holder has named.
	Entry        wire.EvidenceRef   `json:"entry"`
	Evidence     []wire.EvidenceRef `json:"evidence,omitempty"`
	Certificates []wire.ID          `json:"destruction_certificates,omitempty"`
	// Repetition is missing if no data had come back from a backup until the package was made.
	Repetition *repetition `json:"repetition,omitempty"`
}

// repetition is what has become of data that had come back; with a legal hold it is there again.
type repetition struct {
	At     wire.Timestamp   `json:"at"`
	Result requests.Result  `json:"result"`
	Entry  wire.EvidenceRef `json:"entry"`
}

// unasked is a component that has data of people and that no request asks.
type unasked struct {
	Component string        `json:"component"`
	Holds     string        `json:"holds"`
	Reason    string        `json:"reason"`
	EndsAfter wire.Duration `json:"ends_after,omitzero"`
}

// key is a ring of the person that K18 was asked to destroy.
type key struct {
	Purpose     string            `json:"purpose"`
	Year        int               `json:"year,omitzero"`
	Retention   string            `json:"retention,omitzero"`
	State       requests.KeyState `json:"state"`
	Certificate wire.ID           `json:"certificate,omitzero"`
}

// decision is one of the controller.
type decision struct {
	Decision requests.Verdict `json:"decision"`
	Holder   string           `json:"holder"`
	At       wire.Timestamp   `json:"at"`
}

// describe returns what the package says about a request.
func (m Maker) describe(request requests.Request, earlier []wire.EvidenceRef, now time.Time) account {
	made := account{
		ID: request.ID, Kind: request.Kind, Subject: request.Subject, OnBehalf: request.OnBehalf(),
		Area: request.Area, Opened: wire.At(request.Opened), Due: wire.At(request.Due),
		Delayed: !request.Delayed.IsZero(), Evidence: request.Entries, WithoutProof: earlier,
	}
	if request.Kind == requests.Erasure {
		made.AfterRestore = afterRestore
	}
	for _, each := range request.Parts {
		confirmed := part{
			Component: each.Component, State: each.State, Round: each.Round, Confirmed: wire.At(each.Confirmed),
			Entry: each.Evidence, Evidence: each.Said.Evidence, Certificates: each.Said.Certificates,
		}
		if last := each.Repetition; !last.At.IsZero() {
			confirmed.Repetition = &repetition{last.At, last.Result, last.Evidence}
		}
		made.Holders = append(made.Holders, confirmed)
	}
	for _, each := range m.NotAsked {
		made.NotAsked = append(made.NotAsked, unasked(each))
	}
	for _, each := range request.Keys {
		made.Keys = append(made.Keys, key{
			Purpose: each.Purpose, Year: each.Year, Retention: each.Class, State: each.StateAt(now),
			Certificate: each.Certificate.ID,
		})
	}
	for _, each := range request.Decisions {
		made.Decisions = append(made.Decisions, decision{each.Verdict, each.Holder, wire.At(each.At)})
	}
	return made
}
