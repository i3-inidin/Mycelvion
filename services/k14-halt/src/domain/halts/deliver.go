// What leaves the book: entries that K13 has taken, events that the transport has stored, follow-ups
// that K19 has confirmed (K14 LLD 3.6 and 3.7).

package halts

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// revoker is the component that has to revoke its open action tokens because of a halt.
const revoker = "k19"

// Patience is how long an entry may wait for K13 without a mark in the chain.
const Patience = 30 * time.Second

// Sent says what has reached its receiver.
type Sent struct {
	// Entry and Event are the last ones; everything before them has arrived too.
	Entry string  `json:"entry,omitzero"`
	Event wire.ID `json:"event,omitzero"`
	// Revoked is a halt whose follow-up is done.
	Revoked *Revocation `json:"revoked,omitzero"`
}

// Revocation is the follow-up at K19 of a halt that came into force at a certain time.
type Revocation struct {
	Halt   wire.ID        `json:"halt"`
	Since  wire.Timestamp `json:"since"`
	Scope  Scope          `json:"scope"`
	Target string         `json:"target,omitzero"`
	Origin Origin         `json:"origin"`
}

// Revocations returns the follow-ups that K19 has not confirmed yet. A halt that is over has none:
// the tokens from before it have ended long ago, and those from after it are allowed.
func (b *Book) Revocations() []Revocation {
	var open []Revocation
	for _, record := range b.Records {
		if record.InForce() && slices.ContainsFunc(record.FollowUps, FollowUp.open) {
			open = append(open, Revocation{record.ID, record.Since, record.Scope, record.Target, record.Origin})
		}
	}
	return open
}

// open reports whether the component has not confirmed the follow-up yet.
func (f FollowUp) open() bool {
	return f.Done.IsZero()
}

// sent removes what has arrived.
func (b *Book) sent(at wire.Timestamp, sent Sent) {
	b.Journal = after(b.Journal, func(entry Entry) bool { return entry.Key == sent.Entry })
	b.Events = after(b.Events, func(event Event) bool { return event.ID == sent.Event })
	if sent.Revoked == nil {
		return
	}
	// A halt that has come back in the meantime needs a new revocation.
	if record := b.find(sent.Revoked.Halt); record != nil && record.Since.Equal(sent.Revoked.Since.Time) {
		record.FollowUps = []FollowUp{{Component: revoker, Done: at}}
	}
}

// after returns what follows the first element that matches, or everything if none does.
func after[T any](waiting []T, matches func(T) bool) []T {
	return slices.Clone(waiting[slices.IndexFunc(waiting, matches)+1:])
}

// Overdue reports whether a mark has to stand before what waits for K13: the first in the journal has
// waited too long, and no mark covers it. That can be a mark itself; its end is no longer true then.
func (b *Book) Overdue(now time.Time) bool {
	return len(b.Journal) != 0 && !b.Journal[0].Late && now.Sub(b.Journal[0].At.Time) > Patience
}

// late puts a mark before the entries that had to wait. It replaces one that has not arrived.
func (b *Book) late(at wire.Timestamp, origin Origin) {
	if !b.Overdue(at.Time) {
		return
	}
	waiting := slices.DeleteFunc(slices.Clone(b.Journal), func(entry Entry) bool { return entry.Gap != nil })
	for index := range waiting {
		waiting[index].Late = true
	}
	mark := Entry{
		Key: "gap/" + at.String(), At: at, Origin: origin, Principal: Itself,
		Gap: &Gap{From: waiting[0].At, To: at, Entries: len(waiting)},
	}
	b.Journal = append([]Entry{mark}, waiting...)
}
