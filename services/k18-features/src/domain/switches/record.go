// What K18 keeps about the changes besides the state: who made them, when and why.

package switches

import (
	"context"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Text is something that people have written, as K18 keeps it: sealed, so that neither the database
// nor a backup of it tells what it says. The evidence chain has the hash.
type Text struct {
	Hash   wire.Hash
	Sealed []byte
}

// Texts seals and opens texts.
type Texts interface {
	Seal(ctx context.Context, text string) (Text, error)
	// Open returns the text. One that K18 has never had, because it knows a change only from the
	// evidence chain, is empty.
	Open(ctx context.Context, text Text) (string, error)
}

// Record is one change of a feature in one area, and the state there since then (SwitchState of the
// contract).
type Record struct {
	Switch

	Version int64          `json:"version"`
	Changed wire.Timestamp `json:"changed"`
	// ChangedBy, ConfirmedBy and Reason are missing when K18 knows the change only from the evidence
	// chain. ConfirmedBy is the second person, if one was needed.
	ChangedBy     wire.Pseudonym   `json:"changed_by,omitzero"`
	ConfirmedBy   wire.Pseudonym   `json:"confirmed_by,omitzero"`
	Reason        string           `json:"reason,omitzero"`
	Jurisdictions []string         `json:"jurisdictions,omitzero"`
	WarningHash   wire.Hash        `json:"warning_hash,omitzero"`
	Evidence      wire.EvidenceRef `json:"evidence"`

	// Kept is the reason as it is stored.
	Kept Text `json:"-"`
}

// Archive has the changes and the prepared activations.
type Archive interface {
	// Records returns every change of some features in some areas, the newest first.
	Records(ctx context.Context, features []string, areas []wire.Area) ([]Record, error)
	// Challenge returns a prepared activation, or nil when there is none.
	Challenge(ctx context.Context, id wire.ID) (*Challenge, error)
	// Waiting returns the activations of a feature in an area that a second person can confirm.
	Waiting(ctx context.Context, feature string, area wire.Area) ([]*Challenge, error)
}

// into keeps the changes that have led to a state.
func into(state State, records []Record) []Record {
	var kept []Record
	for _, record := range records {
		if record.State == state {
			kept = append(kept, record)
		}
	}
	return kept
}

// latest keeps the newest change of every feature in every area, which is its state.
func latest(records []Record) []Record {
	var kept []Record
	for _, record := range records {
		if !slices.ContainsFunc(kept, func(newer Record) bool {
			return newer.Feature == record.Feature && newer.Area == record.Area
		}) {
			kept = append(kept, record)
		}
	}
	return kept
}
