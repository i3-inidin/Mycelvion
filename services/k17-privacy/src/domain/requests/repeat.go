// The repetition of an erasure: the database of a holder came back from a backup, and the holder has erased once
// more what it had confirmed (K17 LLD 3.6).

package requests

import "github.com/i3-inidin/Mycelvion/libs/go-wire"

// Erased is an erasure as the holder has confirmed it that has to carry it out again.
type Erased struct {
	Request wire.ID        `json:"request"`
	Subject wire.Pseudonym `json:"subject"`
	Due     wire.Timestamp `json:"due"`
	Round   int            `json:"round"`
}

// Repetition is what a holder has said about data that had come back with a backup.
type Repetition struct {
	// At is when the holder has learned that it had to erase again.
	At     wire.Timestamp `json:"at"`
	Result Result         `json:"result"`
	Note   string         `json:"note,omitzero"`
	// Evidence is the entry about it.
	Evidence wire.EvidenceRef `json:"evidence"`
}

// Repeats says whether a confirmation is about something that the holder has confirmed before, also if K17 has to
// ask it again since. Everything else is a confirmation like any other.
func (r *Request) Repeats(component string, said Confirmation) bool {
	part := r.Part(component)
	return !said.Repeated.IsZero() && r.Kind == Erasure && part != nil && !part.Confirmed.IsZero() &&
		part.Said.Result != RefusedHold && part.Said.Round == said.Round
}

// Repeat notes what the holder says now. It changes nothing about the request, which can be over for a long
// time. It returns false when the holder only says again what is known, or something older.
func (p *Part) Repeat(said Confirmation) bool {
	last := p.Repetition
	if said.Repeated.Before(last.At.Time) ||
		said.Repeated.Equal(last.At.Time) && said.Result == last.Result && said.Note == last.Note {
		return false
	}
	p.Repetition = Repetition{At: said.Repeated, Result: said.Result, Note: said.Note}
	return true
}
