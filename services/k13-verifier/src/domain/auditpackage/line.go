// Package auditpackage has the lines of an audit package (contract k13.audit-package.v1, K13 LLD 5.2).
package auditpackage

import (
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Line is one line of a package. One of Package, Checkpoint, Entry and End is there; the other fields
// belong to a checkpoint or to an entry.
type Line struct {
	Package    *Package       `json:"package"`
	Checkpoint *Checkpoint    `json:"checkpoint"`
	Entry      jsontext.Value `json:"entry"`
	End        *End           `json:"end"`

	// Consistency proves that the tree of a checkpoint contains that of the checkpoint before.
	Consistency []wire.Hash `json:"consistency"`
	// Lost says that a restore has lost entries that the checkpoint covers.
	Lost bool `json:"lost"`
	// Inclusion proves that an entry stands at its place in the tree.
	Inclusion []wire.Hash `json:"inclusion"`
	// Withheld says that the personal parts of an entry are left out.
	Withheld bool `json:"withheld"`
}

// Package is what the first line says.
type Package struct {
	ID           wire.ID        `json:"id"`
	Installation string         `json:"installation"`
	Created      wire.Timestamp `json:"created"`
	Selection    Selection      `json:"selection"`
	// Keys is the JSON Web Key Set with the keys that signed the checkpoints.
	Keys jsontext.Value `json:"keys"`
}

// Selection is what was asked for.
type Selection struct {
	From wire.Timestamp `json:"from"`
	To   wire.Timestamp `json:"to"`
	Run  wire.ID        `json:"run"`
	Area wire.Area      `json:"area"`
}

// Everything reports whether the package is about the whole evidence chain.
func (s Selection) Everything() bool {
	return s.From.IsZero() && s.To.IsZero() && s.Gapless()
}

// Gapless reports whether the package has all entries of a time, so that none may be missing between two.
func (s Selection) Gapless() bool {
	return s.Run == "" && s.Area == ""
}

// Checkpoint is a signed checkpoint. Only its note proves something; the other fields repeat it.
type Checkpoint struct {
	Note  string    `json:"note"`
	Epoch uint64    `json:"epoch"`
	Size  uint64    `json:"size"`
	Root  wire.Hash `json:"root"`
	// TimestampToken is the time stamp over the note, if there is one.
	TimestampToken []byte `json:"timestamp_token"`
}

// End is what the last line says: how many lines there were of each kind.
type End struct {
	Checkpoints int `json:"checkpoints"`
	Entries     int `json:"entries"`
}
