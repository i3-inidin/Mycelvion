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

// Repeats says whether a confirmation is about something that the holder has confirmed before. If K17 still waits
// for the holder, it is a confirmation like any other.
func (r *Request) Repeats(component string, said Confirmation) bool {
	part := r.Part(component)
	return !said.Repeated.IsZero() && r.Kind == Erasure && part != nil && part.Round > 0 &&
		part.State != PartWaiting && part.State != PartRefused
}

// Repeat notes that the holder has erased again. It changes nothing about the request, which can be over for a
// long time. It returns false when the holder only says again what is known.
func (p *Part) Repeat(said Confirmation) bool {
	if p.Repeated.Equal(said.Repeated.Time) {
		return false
	}
	p.Repeated = said.Repeated.Time
	return true
}
