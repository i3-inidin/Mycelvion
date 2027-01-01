// The end of a halt: consent of one or two people, observation, and the end (K14 LLD 3.4).

package halts

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Consents returns how many people have to agree to the release of a halt.
func (h *Halt) Consents() int {
	if h.needsTwo() {
		return 2
	}
	return 1
}

// Approvals returns who has agreed to the release so far.
func (h *Halt) Approvals() []Approval {
	if h.Release == nil {
		return nil
	}
	return h.Release.Approvals
}

// Refuses returns why a person cannot agree to the release of the halt as it is now, or nothing.
func (h *Halt) Refuses(person wire.Pseudonym) Fault {
	approvals := h.Approvals()
	switch {
	case h.State != Active || h.Scope == System:
		return WrongState
	case len(approvals) > 0 && approvals[0].Author == person:
		return SamePerson
	}
	return ""
}

// approve takes a person's consent to a release. With the last one the observation begins.
func (b *Book) approve(at wire.Timestamp, approve Approve) Outcome {
	record := b.find(approve.Halt)
	if record == nil {
		return Outcome{Fault: Unknown}
	}
	before := record.Approvals()
	if slices.ContainsFunc(before, approve.Approval.same) {
		return Outcome{Halt: record.copied()} // a repeat
	}
	if fault := record.Refuses(approve.Approval.Author); fault != "" {
		return Outcome{Fault: fault}
	}
	if b.outdated(record, approve.Revision) {
		return Outcome{Fault: Changed}
	}
	last := len(before)+1 == record.Consents()
	if !slices.EqualFunc(before, approve.Before, Approval.same) || last != (approve.Statement != nil) {
		// Another consent came or lapsed after K14 had prepared this one, so the signed statement does
		// not say what would happen now. Prepared anew, this one can count.
		return Outcome{Fault: Changed}
	}
	release := &Release{
		Approvals:          append(slices.Clone(before), approve.Approval),
		ObservationMinutes: approve.Minutes,
		Statement:          approve.Statement,
	}
	if record.Release != nil {
		release.ObservationMinutes = max(release.ObservationMinutes, record.Release.ObservationMinutes)
	}
	record.Release = release
	if last {
		b.observe(at, record, release.ObservationMinutes, ReleaseChange{
			SecondPerson: len(before) > 0, JustificationHash: hashOf(approve.Approval.Justification),
			StatementHash: approve.StatementHash,
		}, approve.Cause)
		return Outcome{Halt: record.copied()}
	}
	release.ConfirmUntil = wire.At(at.Add(secondPerson))
	b.noteRelease(at, record, approve.Cause, ReleaseChange{
		Change: approved, JustificationHash: hashOf(approve.Approval.Justification),
	})
	return Outcome{Halt: record.copied()}
}

// observe begins the observation: the halt still stops actions, and it can come back.
func (b *Book) observe(at wire.Timestamp, record *Record, minutes int, change ReleaseChange, cause Cause) {
	until := wire.At(at.Add(time.Duration(minutes) * time.Minute))
	record.State, record.ObservationUntil, b.changed = Observation, until, true
	change.Change, change.ObservationUntil = observation, until
	name := b.noteRelease(at, record, cause, change)
	b.revise(record)
	b.announce(at, name, eventReleased, EventData{Halt: record.ID, ObservationUntil: until})
}

// end is the end of the observation: the halt stops nothing any more.
func (b *Book) end(at wire.Timestamp, record *Record) {
	record.State, record.Released, record.ObservationUntil, b.changed = Released, at, wire.Timestamp{}, true
	name := b.noteRelease(at, record, itself(record.Origin), ReleaseChange{
		Change: ended, Automatic: record.Scope == System,
	})
	b.revise(record)
	b.announce(at, name, eventEnded, EventData{Halt: record.ID})
}

// lapseRelease forgets the consent of the first person, because no second one came in time.
func (b *Book) lapseRelease(at wire.Timestamp, record *Record) {
	record.Release = nil
	b.noteRelease(at, record, itself(record.Origin), ReleaseChange{Change: lapsed})
}
