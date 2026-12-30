// Ordering a halt, the second person, and the return of a halt from its observation (K14 LLD 3.2 to
// 3.4).

package halts

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// order takes an order: a new halt, a repeat of an earlier order, or the consent of the second person.
func (b *Book) order(at wire.Timestamp, order Order) Outcome {
	if use, known := b.Used[order.Key]; known {
		if use.Content != order.Content {
			return Outcome{Fault: KeyReused}
		}
		return b.outcome(use.Halt)
	}
	record := b.waiting(order)
	switch {
	case record != nil:
		b.consent(at, record, order.Cause)
	case b.full(order.Scope):
		return Outcome{Fault: LimitReached}
	default:
		record = b.begin(at, order)
	}
	b.learn(at, order.Scope, order.Cause)
	b.Used[order.Key] = Use{Halt: record.ID, Content: order.Content, At: at}
	return Outcome{Halt: record.copied()}
}

// outcome returns the halt a command is about as it is now.
func (b *Book) outcome(id wire.ID) Outcome {
	record := b.find(id)
	if record == nil {
		return Outcome{Fault: Unknown}
	}
	return Outcome{Halt: record.copied()}
}

// waiting returns the pending halt of the installation that an order confirms: two people who order
// the same at the same moment must not wait for each other.
func (b *Book) waiting(order Order) *Record {
	if order.Scope != Installation || order.ReviewRef != "" {
		return nil
	}
	for _, record := range b.Records {
		if record.State == Pending && record.Effect == order.Effect &&
			record.Authors[0] != order.Cause.Principal {
			return record
		}
	}
	return nil
}

// begin makes a new halt. One of the installation waits for a second person, unless there is a
// documented review.
func (b *Book) begin(at wire.Timestamp, order Order) *Record {
	record := b.add(at, Halt{
		ID: order.ID, Scope: order.Scope, Target: order.Target, Effect: order.Effect,
		Reason: order.Reason, ReviewRef: order.ReviewRef,
	}, order.Cause)
	record.Revoke = order.Revoke && order.Scope != Key
	if record.needsTwo() && order.ReviewRef == "" {
		record.State, record.ConfirmUntil = Pending, wire.At(at.Add(secondPerson))
		b.noteHalt(at, record, order.Cause, ordered)
		return record
	}
	b.activate(at, record, order.Cause, activated)
	b.disturb(at, order.Cause.Origin, func(other *Record) bool {
		return other.Scope == Installation || (other.Scope == record.Scope && other.Target == record.Target)
	})
	return record
}

// confirm takes the consent of the second person.
func (b *Book) confirm(at wire.Timestamp, confirm Confirm) Outcome {
	record := b.find(confirm.Halt)
	switch {
	case record == nil:
		return Outcome{Fault: Unknown}
	case record.State == Active && len(record.Authors) == 2 && record.Authors[1] == confirm.Cause.Principal:
		return Outcome{Halt: record.copied()} // a repeat
	case record.State != Pending:
		return Outcome{Fault: WrongState}
	case record.Authors[0] == confirm.Cause.Principal:
		return Outcome{Fault: SamePerson}
	}
	b.consent(at, record, confirm.Cause)
	b.learn(at, record.Scope, confirm.Cause)
	return Outcome{Halt: record.copied()}
}

// consent brings a pending halt into force.
func (b *Book) consent(at wire.Timestamp, record *Record, cause Cause) {
	record.Authors = append(record.Authors, cause.Principal)
	b.activate(at, record, cause, activated)
	b.disturb(at, cause.Origin, func(other *Record) bool { return other.Scope == Installation })
}

// activate brings a halt into force, for the first time or again. A release that was under way is void.
func (b *Book) activate(at wire.Timestamp, record *Record, cause Cause, change string) {
	record.State, b.changed = Active, true
	record.ConfirmUntil, record.ObservationUntil, record.Release = wire.Timestamp{}, wire.Timestamp{}, nil
	if record.Revoke {
		record.Since, record.FollowUps = at, []FollowUp{{Component: revoker}}
	}
	name := b.noteHalt(at, record, cause, change)
	b.announce(at, name, eventHalted, EventData{
		Halt: record.ID, Scope: record.Scope, Target: record.Target, Effect: record.Effect,
		Reason: record.Reason.Code, Returned: change == returned,
	})
}

// disturb ends the observation of halts: something new has happened, so they are in force again.
// System halts are not among them, because only their own signal ends or renews them.
func (b *Book) disturb(at wire.Timestamp, origin Origin, concerned func(*Record) bool) {
	for _, record := range b.Records {
		if record.State == Observation && record.Scope != System && concerned(record) {
			b.activate(at, record, itself(origin), returned)
		}
	}
}

// lapse ends a halt that nobody confirmed. It never stopped anything, so the state does not change.
func (b *Book) lapse(at wire.Timestamp, record *Record) {
	record.State, record.Released, record.ConfirmUntil = Lapsed, at, wire.Timestamp{}
	b.noteHalt(at, record, itself(record.Origin), lapsed)
}
