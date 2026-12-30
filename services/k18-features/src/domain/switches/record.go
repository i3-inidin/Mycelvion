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
	// ChangedBy and Reason are missing when K18 knows the change only from the evidence chain.
	ChangedBy     wire.Pseudonym   `json:"changed_by,omitzero"`
	Reason        string           `json:"reason,omitzero"`
	Jurisdictions []string         `json:"jurisdictions,omitzero"`
	WarningHash   wire.Hash        `json:"warning_hash,omitzero"`
	Evidence      wire.EvidenceRef `json:"evidence"`

	// Kept is the reason as it is stored.
	Kept Text `json:"-"`
}

// Records are the stored changes.
type Records interface {
	// Records returns every change of some features in some areas, the newest first.
	Records(ctx context.Context, features []string, areas []wire.Area) ([]Record, error)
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
