package halts

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// seen lets a person agree to the release of a halt as they have seen it, which can be long ago.
func (f *fixture) seen(person wire.Pseudonym, halt Halt) Outcome {
	f.Helper()
	approve := Approve{
		Halt: halt.ID, Revision: halt.Revision, Before: halt.Approvals(), Minutes: 15, Cause: cause(person),
		Approval: Approval{Author: person, Justification: "the offers are corrected", Approved: wire.At(f.now)},
	}
	if len(approve.Before)+1 == halt.Consents() {
		approve.Statement, approve.StatementHash = []byte(`{}`), wire.SHA256([]byte(`{}`))
	}
	return f.apply(Command{Approve: &approve})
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

// The second person has to have seen the consent of the first one, and also that it has lapsed: what they agree to
// is then another thing.
func TestSecondPersonSeesTheFirst(t *testing.T) {
	f := newFixture(t)
	page := f.installation()
	first := f.halted(f.approve(anna, page.ID, 60))
	if first.Revision <= page.Revision || first.State != Active {
		t.Errorf("halt %+v, %d before the consent", first, page.Revision)
	}
	f.refused(f.seen(bert, page), Changed)
	f.later(secondPerson)
	f.refused(f.seen(bert, first), Changed)

	lapsed := f.phase(page.ID, Active)
	again := f.halted(f.seen(bert, lapsed))
	if again.State != Active || len(again.Release.Approvals) != 1 {
		t.Errorf("the first consent after the lapse: %+v", again)
	}
	if halt := f.halted(f.seen(anna, again)); halt.State != Observation {
		t.Errorf("halt %+v", halt)
	}
}

// Whoever agrees once more from their old page learns that somebody else has to, and not that the halt has
// changed: they have changed it themselves. The same consent sent again gets the halt as it is.
func TestFirstPersonAgain(t *testing.T) {
	f := newFixture(t)
	page := f.installation()
	approve := Command{Approve: &Approve{
		Halt: page.ID, Revision: page.Revision, Minutes: 60, Cause: cause(anna),
		Approval: Approval{Author: anna, Justification: "all is corrected", Approved: wire.At(f.now)},
	}}
	first := f.halted(f.apply(approve))
	f.now = f.now.Add(time.Second)
	f.refused(f.seen(anna, page), SamePerson)
	if halt := f.halted(f.apply(approve)); halt.Revision != first.Revision || len(halt.Release.Approvals) != 1 {
		t.Errorf("halt %+v, after the first time %+v", halt, first)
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

// A log from before there were revisions is carried out as it was then: its releases name none. The halts have
// theirs all the same, because their changes were always counted.
func TestLogFromBefore(t *testing.T) {
	var book Book
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
	apply := func(command Command) {
		t.Helper()
		now = now.Add(time.Second)
		command.At = wire.At(now)
		outcome := book.Apply(command)
		if outcome.Fault != "" {
			t.Fatal(outcome.Fault)
		}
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
	for id, changes := range map[wire.ID]int{first.ID: 3, second.ID: 1} {
		if halt, _ := book.Halt(id); halt.Revision != changes || halt.State != Active {
			t.Errorf("halt %+v after %d changes", halt, changes)
		}
	}
}
