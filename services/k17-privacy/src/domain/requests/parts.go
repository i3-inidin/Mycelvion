// The part of one holder: what it confirms, and which confirmation counts.

package requests

import (
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Result is what a holder confirms.
type Result string

// The results of the contract.
const (
	Done        Result = "done"
	NothingHeld Result = "nothing_held"
	Partial     Result = "partial"
	RefusedHold Result = "refused_legal_hold"
)

// PartState is where the part of a holder stands: it waits, or it is the result that the holder has
// confirmed.
type PartState string

// The states of a part.
const (
	PartWaiting PartState = "waiting"
	PartPartial PartState = PartState(Partial)
	PartRefused PartState = PartState(RefusedHold)
	PartSettled PartState = "settled"
)

// Part is what one holder has to do for a request.
type Part struct {
	Component string
	// First says that the others are asked after this one.
	First bool
	// Exports says that the holder can hand over the data of a person.
	Exports bool
	State   PartState
	// Round is how often K17 has asked for something new, and Asked when it asked the last time. Asked is
	// zero as long as K17 has to wait before the next round.
	Round int
	Asked time.Time
	// Said is the last confirmation, Confirmed its time and Evidence its entry. They stay when a new
	// round begins.
	Said      Confirmation
	Confirmed time.Time
	Evidence  wire.EvidenceRef
	// Repeated is when the holder last learned that it had to erase again, and Repetition is the entry about it.
	Repeated   time.Time
	Repetition wire.EvidenceRef
}

// Confirmation is what a holder says about its part, as the contract has it.
type Confirmation struct {
	Result Result `json:"result"`
	// Round is that of the event on which the holder has acted.
	Round        int                `json:"round"`
	Export       string             `json:"export_ref,omitzero"`
	Evidence     []wire.EvidenceRef `json:"evidence,omitempty"`
	Certificates []wire.ID          `json:"destruction_certificates,omitempty"`
	Objects      []wire.ID          `json:"objects,omitempty"`
	Note         string             `json:"note,omitzero"`
	// Repeated is when the holder has learned that it has to erase again; zero in every other confirmation.
	Repeated wire.Timestamp `json:"repeated,omitzero"`
}

// same says whether two confirmations have the same content.
func (c Confirmation) same(other Confirmation) bool {
	return c.Result == other.Result && c.Round == other.Round && c.Export == other.Export && c.Note == other.Note &&
		slices.Equal(c.Evidence, other.Evidence) && slices.Equal(c.Certificates, other.Certificates) &&
		slices.Equal(c.Objects, other.Objects)
}

// fault returns an error if a confirmation says what cannot be for this kind of request. Data that nobody
// could fetch would never reach the person, so a holder without an export cannot say that it has some.
func (c Confirmation) fault(kind Kind, exports bool) error {
	text := ""
	switch {
	case c.Result == RefusedHold && kind != Erasure:
		text = "a legal hold only keeps data from an erasure"
	case c.Export != "" && kind != Access:
		text = "only an access request hands data over"
	case c.Export != "" && !exports, c.Export == "" && kind == Access && c.Result == Done:
		text = "nobody can fetch the data of the person"
	case len(c.Objects) > 0 && c.Result != Partial:
		text = "objects are only open in a partial result"
	default:
		return nil
	}
	return fmt.Errorf("%w: %s", ErrUnfit, text)
}

// final says whether the holder has nothing more to add in this round.
func (p *Part) final() bool {
	return p.State == PartState(Done) || p.State == PartState(NothingHeld) || p.State == PartSettled
}

// again lets a part wait for a new round.
func (p *Part) again() { p.State, p.Asked = PartWaiting, time.Time{} }

// Part returns the part of a component; nil if the request has none.
func (r *Request) Part(component string) *Part {
	index := slices.IndexFunc(r.Parts, func(each Part) bool { return each.Component == component })
	if index < 0 {
		return nil
	}
	return &r.Parts[index]
}

// Confirm records what a holder has done. It returns false when the holder only says again what is known.
//
// When K02 has erased the person, what others have confirmed before does not count any more, and neither
// does what K18 has destroyed: until then something could still come under the pseudonym.
func (r *Request) Confirm(component string, said Confirmation, now time.Time) (bool, error) {
	part := r.Part(component)
	if part == nil || part.Round == 0 {
		return false, ErrHolder
	}
	if !part.Confirmed.IsZero() && part.Said.same(said) {
		return false, nil
	}
	if !r.Ended.IsZero() || part.Asked.IsZero() || part.Round != said.Round || part.final() {
		return false, ErrConfirmed
	}
	if err := said.fault(r.Kind, part.Exports); err != nil {
		return false, err
	}
	part.State, part.Said, part.Confirmed = PartState(said.Result), said, now
	if part.First && said.Result != RefusedHold {
		for index := range r.Parts {
			if other := &r.Parts[index]; !other.First && other.Round > 0 {
				other.again()
			}
		}
		r.renew()
	}
	return true, nil
}
