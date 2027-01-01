package halts

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// One person releases a halt; it still stops actions until its observation is over.
func TestRelease(t *testing.T) {
	f := newFixture(t)
	id := f.order(anna, Agent, agent).ID
	f.left([]string{"k14.halt active"}, []string{eventHalted})
	f.refused(f.approve(bert, wire.NewID(), 15), Unknown)

	halt := f.halted(f.approve(bert, id, 15))
	if halt.State != Observation || halt.Release.Statement == nil ||
		!halt.ObservationUntil.Equal(f.now.Add(15*time.Minute)) {
		t.Errorf("halt %+v", halt)
	}
	change := f.left([]string{"k14.release observation"}, []string{eventReleased})[0].Release
	if change.SecondPerson || change.Automatic || change.StatementHash != wire.SHA256(halt.Release.Statement) ||
		change.JustificationHash != wire.SHA256([]byte("the offers are corrected")) || change.Decision == "" {
		t.Errorf("entry %+v", change)
	}
	f.refused(f.approve(anna, id, 15), WrongState)

	f.later(15*time.Minute - time.Millisecond)
	f.phase(id, Observation)
	f.later(time.Millisecond)
	f.phase(id, Released)
	entry := f.left([]string{"k14.release ended"}, []string{eventEnded})[0]
	if entry.Principal != Itself || entry.Release.Automatic {
		t.Errorf("entry %+v", entry)
	}
}

// The installation comes back with two different people, after the longer of their two observations.
func TestReleaseOfTheInstallation(t *testing.T) {
	f := newFixture(t)
	id := f.installation().ID
	f.left([]string{"k14.halt ordered", "k14.halt active"}, []string{eventHalted})

	halt := f.halted(f.approve(anna, id, 90))
	if halt.State != Active || !halt.Release.ConfirmUntil.Equal(f.now.Add(secondPerson)) {
		t.Errorf("halt %+v", halt)
	}
	f.left([]string{"k14.release approved"}, nil)
	f.now = f.now.Add(time.Second)
	f.refused(f.approve(anna, id, 90), SamePerson)

	f.later(secondPerson)
	if halt := f.phase(id, Active); halt.Release != nil {
		t.Errorf("release %+v", halt.Release)
	}
	f.left([]string{"k14.release lapsed"}, nil)

	f.halted(f.approve(anna, id, 90))
	halt = f.halted(f.approve(bert, id, 60))
	if halt.State != Observation || halt.Release.ObservationMinutes != 90 || len(halt.Release.Approvals) != 2 {
		t.Errorf("halt %+v", halt)
	}
	entries := f.left([]string{"k14.release approved", "k14.release observation"}, []string{eventReleased})
	if !entries[1].Release.SecondPerson || entries[1].Principal != bert {
		t.Errorf("entry %+v", entries[1])
	}
}

// A statement is signed for the people who have agreed at that moment. If that has changed, it does
// not count.
func TestStatementMustFit(t *testing.T) {
	f := newFixture(t)
	id := f.installation().ID
	f.halted(f.approve(anna, id, 60))
	halt, _ := f.book.Halt(id)
	late := Approve{
		Halt: id, Revision: halt.Revision, Before: halt.Approvals(), Minutes: 60, Cause: cause(bert),
		Approval:  Approval{Author: bert, Justification: "all is corrected", Approved: wire.At(f.now)},
		Statement: []byte(`{}`), StatementHash: wire.SHA256([]byte(`{}`)),
	}
	f.later(secondPerson) // the consent of the first person has lapsed
	f.refused(f.apply(Command{Approve: &late}), Changed)
	f.phase(id, Active)

	unsigned := late
	f.halted(f.approve(anna, id, 60))
	halt, _ = f.book.Halt(id)
	unsigned.Revision, unsigned.Before, unsigned.Statement = halt.Revision, halt.Approvals(), nil
	f.refused(f.apply(Command{Approve: &unsigned}), Changed)
	f.phase(id, Active)
}

// The same consent twice, as after the loss of the leader, changes nothing, also when the halt has come back
// between the two.
func TestRepeatOfAnApproval(t *testing.T) {
	f := newFixture(t)
	ordered := f.order(anna, Tool, "mail-gateway")
	approve := Command{Approve: &Approve{
		Halt: ordered.ID, Revision: ordered.Revision, Minutes: 15, Cause: cause(anna),
		Approval:  Approval{Author: anna, Justification: "all is corrected", Approved: wire.At(f.now)},
		Statement: []byte(`{}`), StatementHash: wire.SHA256([]byte(`{}`)),
	}}
	f.halted(f.apply(approve))
	f.left([]string{"k14.halt active", "k14.release observation"}, []string{eventHalted, eventReleased})
	f.now = f.now.Add(time.Second)
	if halt := f.halted(f.apply(approve)); halt.State != Observation {
		t.Errorf("halt %+v", halt)
	}
	f.left(nil, nil)

	f.order(bert, Tool, "mail-gateway")
	f.refused(f.apply(approve), Changed)
	f.phase(ordered.ID, Active)
}

// A new halt ends the observation of the same target, and of the installation whatever it is about.
func TestReturnFromObservation(t *testing.T) {
	f := newFixture(t)
	agentHalt := f.order(anna, Agent, agent).ID
	toolHalt := f.order(anna, Tool, "mail-gateway").ID
	installation := f.installation().ID
	for _, id := range []wire.ID{agentHalt, toolHalt} {
		f.halted(f.approve(anna, id, 15))
	}
	f.halted(f.approve(anna, installation, 60))
	f.halted(f.approve(bert, installation, 60))
	f.left(f.waiting())

	f.order(bert, Tool, "mail-gateway")
	f.phase(agentHalt, Observation)
	if halt := f.phase(toolHalt, Active); halt.Release != nil || !halt.ObservationUntil.IsZero() {
		t.Errorf("halt %+v", halt)
	}
	f.phase(installation, Active)
	entries := f.left([]string{"k14.halt active", "k14.halt returned", "k14.halt returned"},
		[]string{eventHalted, eventHalted, eventHalted})
	if entries[1].Principal != Itself || entries[1].Halt.Authority != ByWatcher || entries[1].Halt.SecondPerson {
		t.Errorf("entry %+v", entries[1])
	}
}
