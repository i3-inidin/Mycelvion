package halts

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// seen lets a person agree to the release of a halt as they have seen it, which can be long ago.
func (f *fixture) seen(person wire.Pseudonym, halt Halt) Outcome {
	f.Helper()
	current, _ := f.book.Halt(halt.ID)
	return f.apply(Command{Approve: &Approve{
		Halt: halt.ID, Revision: halt.Revision, Before: current.Approvals(), Minutes: 15, Cause: cause(person),
		Approval:  Approval{Author: person, Justification: "the offers are corrected", Approved: wire.At(f.now)},
		Statement: []byte(`{}`), StatementHash: wire.SHA256([]byte(`{}`)),
	}})
}

// A halt that has come back is not released by somebody who does not know that yet, and nothing changes.
// It says since when it is in force and why it came back.
func TestHaltThatHasComeBack(t *testing.T) {
	f := newFixture(t)
	page := f.order(anna, Tool, "mail-gateway")
	if !page.Since.Equal(f.now) || page.Returned != nil {
		t.Errorf("halt %+v", page)
	}
	f.now = f.now.Add(time.Minute)
	f.halted(f.approve(bert, page.ID, 15))
	f.now = f.now.Add(time.Minute)
	other := f.order(anna, Tool, "mail-gateway").ID

	back := f.phase(page.ID, Active)
	if back.Revision <= page.Revision || !back.Since.Equal(f.now) || !back.Created.Equal(page.Created.Time) ||
		back.Returned == nil || *back.Returned != (Return{Cause: ByHalt, Halt: other}) {
		t.Errorf("halt %+v, returned %+v", back, back.Returned)
	}
	before := f.encode(&f.book)
	f.refused(f.seen(bert, page), Changed)
	if after := f.encode(&f.book); after != before {
		t.Errorf("book\n%s\nbefore the refusal\n%s", after, before)
	}
	if halt := f.halted(f.seen(bert, back)); halt.State != Observation || halt.Returned == nil {
		t.Errorf("halt %+v", halt)
	}
}

// The consent of the first person, and that it has lapsed, makes no new revision: the second person can use
// the one from before.
func TestConsentMakesNoRevision(t *testing.T) {
	f := newFixture(t)
	page := f.installation()
	f.halted(f.approve(anna, page.ID, 60))
	if halt := f.phase(page.ID, Active); halt.Revision != page.Revision {
		t.Errorf("revision %d after the consent, %d before", halt.Revision, page.Revision)
	}
	f.later(secondPerson)
	f.halted(f.approve(anna, page.ID, 60))
	if halt := f.halted(f.seen(bert, page)); halt.State != Observation {
		t.Errorf("halt %+v", halt)
	}
}

// Every state of a halt has a revision of its own, and a later one a higher.
func TestEveryStateHasItsRevision(t *testing.T) {
	f := newFixture(t)
	pending := f.order(anna, Installation, "")
	last := pending.Revision
	higher := func(state Phase) {
		t.Helper()
		halt := f.phase(pending.ID, state)
		if halt.Revision <= last {
			t.Errorf("%s: revision %d after %d", state, halt.Revision, last)
		}
		last = halt.Revision
	}
	if last < 1 || !pending.Since.IsZero() {
		t.Errorf("halt %+v", pending)
	}
	f.halted(f.apply(Command{Confirm: &Confirm{Halt: pending.ID, Revision: last, Cause: cause(bert)}}))
	higher(Active)
	f.halted(f.approve(anna, pending.ID, 60))
	f.halted(f.approve(bert, pending.ID, 60))
	higher(Observation)
	f.apply(Command{Anomaly: &Anomaly{Found: wire.At(f.now), Scope: Tool, Subject: "crm", Origin: origin()}})
	higher(Active)
	halt, _ := f.book.Halt(pending.ID)
	if want := (Return{Cause: ByAnomaly, Dimension: Tool, Subject: "crm"}); *halt.Returned != want {
		t.Errorf("returned %+v", halt.Returned)
	}
	f.halted(f.approve(anna, pending.ID, 60))
	f.halted(f.approve(bert, pending.ID, 60))
	higher(Observation)
	f.later(time.Hour)
	higher(Released)
}

// A log from before there were revisions is carried out as it was then. The first command of this version
// gives every halt one, and it is the same whatever snapshot a node began with.
func TestLogFromBefore(t *testing.T) {
	var book Book
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	apply := func(command Command) Halt {
		t.Helper()
		now = now.Add(time.Second)
		command.At = wire.At(now)
		outcome := book.Apply(command)
		if outcome.Fault != "" {
			t.Fatal(outcome.Fault)
		}
		return outcome.Halt
	}
	release := func(id wire.ID) {
		t.Helper()
		apply(Command{Approve: &Approve{
			Halt: id, Minutes: 15, Cause: cause(bert),
			Approval:  Approval{Author: bert, Justification: "all is corrected", Approved: wire.At(now)},
			Statement: []byte(`{}`),
		}})
	}
	apply(Command{Found: &Found{ID: wire.NewID(), Origin: origin()}})
	first, second := newOrder(anna, Tool, "mail-gateway"), newOrder(anna, Tool, "mail-gateway")
	apply(Command{Order: &first})
	release(first.ID)
	apply(Command{Order: &second}) // brings the first one back
	if halt, _ := book.Halt(first.ID); halt.Revision != 0 || halt.State != Active || !book.Due(now) {
		t.Errorf("halt %+v", halt)
	}

	apply(Command{Form: Form})
	for id, changes := range map[wire.ID]int{first.ID: 3, second.ID: 1} {
		if halt, _ := book.Halt(id); halt.Revision != changes {
			t.Errorf("revision %d after %d changes", halt.Revision, changes)
		}
	}
	if book.Due(now) {
		t.Error("the halts need revisions again")
	}
}
