// What others may read of the book: the state for components, and halts for people.

package halts

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// State is what components follow (k14.halt.v1, State): halts in force, without people and texts.
type State struct {
	Version       int64          `json:"version"`
	Issued        wire.Timestamp `json:"issued"`
	EvidenceChain string         `json:"evidence_chain"`
	Halts         []CurrentHalt  `json:"halts"`
}

// CurrentHalt is a halt as components see it.
type CurrentHalt struct {
	ID     wire.ID `json:"id"`
	Scope  Scope   `json:"scope"`
	Target string  `json:"target,omitzero"`
	// Effect is what the halt stops now: during its observation only actions.
	Effect           Effect         `json:"effect"`
	Reason           Reason         `json:"reason"`
	State            Phase          `json:"state"`
	Created          wire.Timestamp `json:"created"`
	ObservationUntil wire.Timestamp `json:"observation_until,omitzero"`
}

// State returns the state for components, vouched for at a time.
func (b *Book) State(issued wire.Timestamp) State {
	state := State{Version: b.Version, Issued: issued, EvidenceChain: "ok", Halts: []CurrentHalt{}}
	for _, record := range b.Records {
		if !record.InForce() {
			continue
		}
		current := CurrentHalt{
			ID: record.ID, Scope: record.Scope, Target: record.Target, Effect: record.Effect,
			Reason: Reason{Code: record.Reason.Code}, State: record.State,
			Created: record.Created, ObservationUntil: record.ObservationUntil,
		}
		if record.State == Observation {
			current.Effect = ReadOnly
		} else if record.Reason.Code == EvidenceMissing {
			state.EvidenceChain = "missing"
		}
		state.Halts = append(state.Halts, current)
	}
	return state
}

// Waiting is what takes effect only when a second person agrees to it (K14 LLD 3.3 and 3.4).
type Waiting struct{ Halts, Releases int }

// Waiting counts what waits for a second person.
func (b *Book) Waiting() Waiting {
	var waiting Waiting
	for _, record := range b.Records {
		switch {
		case record.State == Pending:
			waiting.Halts++
		case record.State == Active && record.Release != nil:
			waiting.Releases++
		}
	}
	return waiting
}

// Signalled returns where the halt for a missing component stands, or nothing if none is in force.
func (b *Book) Signalled(reason Code) Phase {
	if record := b.systemHalt(reason); record != nil {
		return record.State
	}
	return ""
}

// Observes reports whether a finding of K15 could bring a halt back.
func (b *Book) Observes() bool {
	return slices.ContainsFunc(b.Records, func(record *Record) bool {
		return record.State == Observation && record.Scope != System
	})
}

// Halt returns one halt with its signed release.
func (b *Book) Halt(id wire.ID) (Halt, bool) {
	record := b.find(id)
	if record == nil {
		return Halt{}, false
	}
	return record.copied(), true
}

// Halts returns halts in a phase, or all, the newest first and at most limit of them.
func (b *Book) Halts(phase Phase, limit int) []Halt {
	var found []Halt
	for _, record := range slices.Backward(b.Records) {
		if len(found) == limit {
			break
		}
		if phase == "" || record.State == phase {
			found = append(found, record.copied())
		}
	}
	return found
}
