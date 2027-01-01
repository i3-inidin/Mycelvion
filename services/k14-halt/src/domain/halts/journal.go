// What the book tells others about a change: an entry of the journal for the evidence chain, and an
// event for other components (K14 LLD 3.6 and 3.7). Both wait in the book until they have arrived.

package halts

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"uuid"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The changes of the evidence types k14.halt and k14.release.
const (
	ordered     = "ordered"
	activated   = "active"
	returned    = "returned"
	lapsed      = "lapsed"
	approved    = "approved"
	observation = "observation"
	ended       = "ended"
)

// The types of events.
const (
	eventHalted   = "k14.halted"
	eventReleased = "k14.released"
	eventEnded    = "k14.observation.ended"
)

// Entry is an entry of the journal. One of its three parts is set.
type Entry struct {
	// Key lets K13 recognise a repeat.
	Key       string         `json:"key"`
	At        wire.Timestamp `json:"at"`
	Origin    Origin         `json:"origin"`
	Principal wire.Pseudonym `json:"principal"`
	Halt      *HaltChange    `json:"halt,omitzero"`
	Release   *ReleaseChange `json:"release,omitzero"`
	Gap       *Gap           `json:"gap,omitzero"`
	// Late says that a mark covers the entry: one that stands before it or has arrived.
	Late bool `json:"late,omitzero"`
}

// HaltChange has the fields of the evidence type k14.halt.
type HaltChange struct {
	Halt         wire.ID        `json:"halt"`
	Change       string         `json:"change"`
	At           wire.Timestamp `json:"at"`
	Scope        Scope          `json:"scope"`
	Target       string         `json:"target,omitzero"`
	Effect       Effect         `json:"effect"`
	Reason       Code           `json:"reason"`
	ReasonHash   wire.Hash      `json:"reason_hash,omitzero"`
	SecondPerson bool           `json:"second_person,omitzero"`
	Review       string         `json:"review,omitzero"`
	Authority    Authority      `json:"authority"`
	Decision     wire.ID        `json:"decision,omitzero"`
}

// ReleaseChange has the fields of the evidence type k14.release.
type ReleaseChange struct {
	Halt              wire.ID        `json:"halt"`
	Change            string         `json:"change"`
	At                wire.Timestamp `json:"at"`
	ObservationUntil  wire.Timestamp `json:"observation_until,omitzero"`
	SecondPerson      bool           `json:"second_person,omitzero"`
	Automatic         bool           `json:"automatic,omitzero"`
	JustificationHash wire.Hash      `json:"justification_hash,omitzero"`
	StatementHash     wire.Hash      `json:"statement_hash,omitzero"`
	Decision          wire.ID        `json:"decision,omitzero"`
}

// Gap has the fields of the evidence type k14.journal.gap: since when entries had to wait, when K13 took
// entries again, and how many had to wait until then.
type Gap struct {
	From    wire.Timestamp `json:"from"`
	To      wire.Timestamp `json:"to"`
	Entries int            `json:"entries"`
}

// Content returns the evidence type of the entry and its fields.
func (e *Entry) Content() (kind string, fields any) {
	switch {
	case e.Halt != nil:
		return "k14.halt", e.Halt
	case e.Release != nil:
		return "k14.release", e.Release
	default:
		return "k14.journal.gap", e.Gap
	}
}

// noteHalt puts a change of a halt into the journal and returns the name of the change. The halt has
// another state since then.
func (b *Book) noteHalt(at wire.Timestamp, record *Record, cause Cause, change string) string {
	name := b.note(record, Entry{At: at, Origin: cause.Origin, Principal: cause.Principal, Halt: &HaltChange{
		Halt: record.ID, Change: change, At: at,
		Scope: record.Scope, Target: record.Target, Effect: record.Effect,
		Reason: record.Reason.Code, ReasonHash: hashOf(record.Reason.Text), Review: record.ReviewRef,
		SecondPerson: len(record.Authors) == 2 && record.Authors[1] == cause.Principal,
		Authority:    cause.Authority, Decision: cause.Decision,
	}})
	b.revise(record)
	return name
}

// noteRelease puts a change of a release into the journal and returns the name of the change.
func (b *Book) noteRelease(at wire.Timestamp, record *Record, cause Cause, change ReleaseChange) string {
	change.Halt, change.At, change.Decision = record.ID, at, cause.Decision
	return b.note(record, Entry{At: at, Origin: cause.Origin, Principal: cause.Principal, Release: &change})
}

// note names an entry after its halt and the number of the change.
func (b *Book) note(record *Record, entry Entry) string {
	record.Changes++
	entry.Key = string(record.ID) + "/" + strconv.Itoa(record.Changes)
	b.Journal = append(b.Journal, entry)
	return entry.Key
}

// hashOf stands for a text that people wrote and that does not leave K14.
func hashOf(text string) wire.Hash {
	if text == "" {
		return ""
	}
	return wire.SHA256([]byte(text))
}

// Event is an event of the contract k14.events.v1 with the time of its change.
type Event struct {
	ID   wire.ID        `json:"id"`
	Kind string         `json:"kind"`
	At   wire.Timestamp `json:"at"`
	Data EventData      `json:"data"`
}

// EventData has the fields of all three types; each type uses its own.
type EventData struct {
	Halt             wire.ID        `json:"halt"`
	Scope            Scope          `json:"scope,omitzero"`
	Target           string         `json:"target,omitzero"`
	Effect           Effect         `json:"effect,omitzero"`
	Reason           Code           `json:"reason,omitzero"`
	Returned         bool           `json:"returned,omitzero"`
	ObservationUntil wire.Timestamp `json:"observation_until,omitzero"`
}

// announce puts an event about a change into the book.
func (b *Book) announce(at wire.Timestamp, change, kind string, data EventData) {
	b.Events = append(b.Events, Event{ID: eventID(at, change), Kind: kind, At: at, Data: data})
}

// eventID makes a UUIDv7 from the time and the name of a change, so that every node gives the event
// the same identifier and a receiver recognises a repeat.
func eventID(at wire.Timestamp, change string) wire.ID {
	sum := sha256.Sum256([]byte(change))
	named := uuid.UUID(sum[:16])
	named[6], named[8] = named[6]&0x0f|0x70, named[8]&0x3f|0x80
	millis := fmt.Sprintf("%012x", at.UnixMilli())
	return wire.ID(millis[:8] + "-" + millis[8:] + named.String()[13:])
}
