// The book: every halt, everything on its way to other components, and what time alone changes.

package halts

import (
	"maps"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The limits and times of the design (K14 LLD 2 and 3).
const (
	// maxOpen bounds the halts that are not over, so that the state stays below what a client reads.
	maxOpen = 2000
	// reserve is for halts of the installation, which must be possible at any time.
	reserve = 100
	// secondPerson is how long a halt or a release waits for the second person.
	secondPerson = 10 * time.Minute
	// keptFor and keptOver bound the halts that are over.
	keptFor  = 90 * 24 * time.Hour
	keptOver = 1000
	// useLife is how long a repeat of an order is recognised.
	useLife = 24 * time.Hour
)

// Book is everything K14 knows. Only Apply changes it; the fields are exported for snapshots.
type Book struct {
	// Founded is when the cluster was formed. Before that the book says nothing about halts.
	Founded wire.Timestamp `json:"founded,omitzero"`
	// Last is the time of the last command.
	Last wire.Timestamp `json:"last,omitzero"`
	// Version names the set of halts in force. It is the time of the last change in milliseconds, so
	// that it also grows when a new cluster replaces a lost one.
	Version int64 `json:"version"`
	// Numbered says that every halt has a revision. A book from before gets them with the first command
	// that has a form, so that all nodes give the same ones, whatever snapshot they began with.
	Numbered bool      `json:"numbered,omitzero"`
	Records  []*Record `json:"records,omitzero"`
	// Used are the orders whose repeat is recognised, by their key.
	Used map[string]Use `json:"used,omitzero"`
	// Roles are what K03 has allowed people, by person, area and scope.
	Roles map[string]Role `json:"roles,omitzero"`
	// Journal and Events wait for K13 and for the event transport, in the order of the changes.
	Journal []Entry `json:"journal,omitzero"`
	Events  []Event `json:"events,omitzero"`

	changed bool
}

// Record is a halt with what only K14 needs to know about it.
type Record struct {
	Halt
	// Origin is the call that ordered the halt. What K14 changes by itself belongs to that run.
	Origin Origin `json:"origin"`
	// Changes counts the changes; journal entries and events are named by the number of theirs.
	Changes int `json:"changes"`
	// Revoke says that K19 has open action tokens to revoke whenever the halt comes into force.
	Revoke bool `json:"revoke,omitzero"`
}

// Use is an order that was taken once.
type Use struct {
	Halt    wire.ID        `json:"halt"`
	Content wire.Hash      `json:"content"`
	At      wire.Timestamp `json:"at"`
}

// Found begins a new cluster.
type Found struct {
	// AfterLoss says that an earlier cluster has lost its data. Nobody knows what was halted, so
	// everything is, until two people have looked.
	AfterLoss bool    `json:"after_loss"`
	ID        wire.ID `json:"id"`
	// Revoke is as in an order.
	Revoke bool   `json:"revoke,omitzero"`
	Origin Origin `json:"origin"`
}

// Apply changes the book. The same commands in the same order give the same book on every node.
func (b *Book) Apply(command Command) Outcome {
	at := command.At
	if at.Before(b.Last.Time) {
		at = b.Last
	}
	b.Last = at
	if b.Used == nil {
		b.Used = map[string]Use{}
	}
	if b.Roles == nil {
		b.Roles = map[string]Role{}
	}
	if command.Form > 0 && !b.Numbered {
		b.number()
	}
	b.due(at)
	outcome := b.apply(at, command)
	if b.changed {
		b.Version, b.changed = max(b.Version+1, at.UnixMilli()), false
	}
	return outcome
}

// number gives every halt its first revision.
func (b *Book) number() {
	b.Numbered = true
	for _, record := range b.Records {
		b.revise(record)
	}
}

// revise gives a halt that has changed its state another revision: the number of this change, so the next
// one is higher.
func (b *Book) revise(record *Record) {
	if b.Numbered {
		record.Revision = record.Changes
	}
}

// outdated reports whether somebody has seen another state of a halt than the one it has.
func (b *Book) outdated(record *Record, seen int) bool {
	return b.Numbered && record.Revision != seen
}

// apply hands the command to its rule.
func (b *Book) apply(at wire.Timestamp, command Command) Outcome {
	switch {
	case command.Found != nil:
		b.found(at, *command.Found)
	case command.Order != nil:
		return b.order(at, *command.Order)
	case command.Confirm != nil:
		return b.confirm(at, *command.Confirm)
	case command.Approve != nil:
		return b.approve(at, *command.Approve)
	case command.Signal != nil:
		b.signal(at, *command.Signal)
	case command.Anomaly != nil:
		b.anomaly(at, *command.Anomaly)
	case command.Roles != nil:
		b.learnAll(at, *command.Roles)
	case command.Sent != nil:
		b.sent(at, *command.Sent)
	case command.Late != nil:
		b.late(at, *command.Late)
	}
	return Outcome{}
}

// found begins the book of a new cluster once.
func (b *Book) found(at wire.Timestamp, found Found) {
	if !b.Founded.IsZero() {
		return
	}
	b.Founded, b.changed = at, true
	if found.AfterLoss {
		halt := Halt{ID: found.ID, Scope: Installation, Effect: Stop, Reason: Reason{Code: StateLost}}
		cause := itself(found.Origin)
		record := b.add(at, halt, cause)
		record.Revoke = found.Revoke
		b.activate(at, record, cause, nil)
	}
}

// itself is the cause of what K14 does on its own account.
func itself(origin Origin) Cause {
	return Cause{Origin: origin, Principal: Itself, Authority: ByWatcher}
}

// add puts a new halt into the book.
func (b *Book) add(at wire.Timestamp, halt Halt, cause Cause) *Record {
	halt.Created, halt.Authors = at, []wire.Pseudonym{cause.Principal}
	record := &Record{Halt: halt, Origin: cause.Origin}
	b.Records = append(b.Records, record)
	return record
}

// find returns the halt with an identifier, or nil.
func (b *Book) find(id wire.ID) *Record {
	index := slices.IndexFunc(b.Records, func(record *Record) bool { return record.ID == id })
	if index < 0 {
		return nil
	}
	return b.Records[index]
}

// full reports whether no further halt of a scope can be taken.
func (b *Book) full(scope Scope) bool {
	limit := maxOpen
	if scope == Installation {
		limit += reserve
	}
	open := 0
	for _, record := range b.Records {
		if !record.Over() {
			open++
		}
	}
	return open >= limit
}

// until returns when time alone changes a halt.
func (r *Record) until() (time.Time, bool) {
	switch {
	case r.State == Pending:
		return r.ConfirmUntil.Time, true
	case r.State == Observation:
		return r.ObservationUntil.Time, true
	case r.State == Active && r.Release != nil:
		return r.Release.ConfirmUntil.Time, true
	case r.Over():
		return r.Released.Add(keptFor), true
	}
	return time.Time{}, false
}

// Due reports whether time alone has something to change, or the halts have no revisions yet, so that a
// command without a part is needed.
func (b *Book) Due(now time.Time) bool {
	if !b.Numbered {
		return true
	}
	for _, record := range b.Records {
		if until, ends := record.until(); ends && !now.Before(until) {
			return true
		}
	}
	for _, role := range b.Roles {
		if now.Sub(role.Decided.Time) >= roleLife {
			return true
		}
	}
	for _, use := range b.Used {
		if now.Sub(use.At.Time) >= useLife {
			return true
		}
	}
	return false
}

// due does what time alone changes.
func (b *Book) due(at wire.Timestamp) {
	for _, record := range b.Records {
		until, ends := record.until()
		if !ends || at.Before(until) {
			continue
		}
		switch record.State {
		case Pending:
			b.lapse(at, record)
		case Observation:
			b.end(at, record)
		case Active:
			b.lapseRelease(at, record)
		}
	}
	b.forget(at)
}

// forget removes what is kept for a limited time only: halts that are over with the texts of people,
// orders whose repeat nobody expects any more, and old roles.
func (b *Book) forget(at wire.Timestamp) {
	over := 0
	for _, record := range b.Records {
		if record.Over() {
			over++
		}
	}
	b.Records = slices.DeleteFunc(b.Records, func(record *Record) bool {
		if !record.Over() || (over <= keptOver && at.Sub(record.Released.Time) < keptFor) {
			return false
		}
		over--
		return true
	})
	maps.DeleteFunc(b.Used, func(_ string, use Use) bool { return at.Sub(use.At.Time) >= useLife })
	maps.DeleteFunc(b.Roles, func(_ string, role Role) bool { return at.Sub(role.Decided.Time) >= roleLife })
}
