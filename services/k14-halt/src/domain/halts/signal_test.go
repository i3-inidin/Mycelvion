package halts

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// signal reports that K13 is missing or back.
func (f *fixture) signal(missing bool) {
	f.Helper()
	f.apply(Command{Signal: &Signal{
		ID: wire.NewID(), Reason: EvidenceMissing, Effect: Stop, Missing: missing, Minutes: 15, Origin: origin(),
	}})
}

// back checks that a halt is in force again, and why.
func (f *fixture) back(id wire.ID, why Return) {
	f.Helper()
	if halt := f.phase(id, Active); halt.Returned == nil || *halt.Returned != why {
		f.Errorf("returned %+v, want %+v", halt.Returned, why)
	}
}

// Without the evidence chain everything halts by itself, once, and no person can release that.
func TestSignalIsMissing(t *testing.T) {
	f := newFixture(t)
	f.signal(false)
	f.left(nil, nil)

	f.signal(true)
	f.signal(true)
	state := f.book.State(wire.At(f.now))
	if len(state.Halts) != 1 || state.Halts[0].Scope != System || state.EvidenceChain != "missing" {
		t.Fatalf("state %+v", state)
	}
	entry := f.left([]string{"k14.halt active"}, []string{eventHalted})[0]
	if entry.Principal != Itself || entry.Halt.Authority != ByWatcher || entry.Halt.Reason != EvidenceMissing {
		t.Errorf("entry %+v", entry)
	}
	f.refused(f.approve(anna, state.Halts[0].ID, 15), WrongState)
}

// When the evidence chain is back, its halt goes into observation by itself.
func TestSignalIsBack(t *testing.T) {
	f := newFixture(t)
	f.signal(true)
	id := f.book.systemHalt(EvidenceMissing).ID
	f.left([]string{"k14.halt active"}, []string{eventHalted})

	f.signal(false)
	f.signal(false)
	halt := f.phase(id, Observation)
	if halt.Release != nil || !halt.ObservationUntil.Equal(f.now.Add(15*time.Minute)) {
		t.Errorf("halt %+v", halt)
	}
	if state := f.book.State(wire.At(f.now)); state.EvidenceChain != "ok" || state.Halts[0].Effect != ReadOnly {
		t.Errorf("state %+v", state)
	}
	if entry := f.left([]string{"k14.release observation"}, []string{eventReleased})[0]; !entry.Release.Automatic {
		t.Errorf("entry %+v", entry.Release)
	}
}

// When it is missing again during the observation, the same halt is in force again; after the observation it is a
// new one.
func TestSignalIsMissingAgain(t *testing.T) {
	f := newFixture(t)
	f.signal(true)
	id := f.book.systemHalt(EvidenceMissing).ID
	f.signal(false)
	f.signal(true)
	f.back(id, Return{Cause: BySignal})

	f.signal(false)
	f.later(15 * time.Minute)
	f.phase(id, Released)
	entries := f.left(
		[]string{
			"k14.halt active", "k14.release observation", "k14.halt returned",
			"k14.release observation", "k14.release ended",
		},
		[]string{eventHalted, eventReleased, eventHalted, eventReleased, eventEnded})
	if !entries[4].Release.Automatic {
		t.Errorf("entry %+v", entries[4].Release)
	}

	f.signal(true)
	if state := f.book.State(wire.At(f.now)); len(state.Halts) != 1 || state.Halts[0].ID == id {
		t.Errorf("a halt that is over has come back: %+v", state)
	}
}

// A new halt of the system ends the observation of the installation, but not of anything else, and a
// halt by people does not renew one of the system.
func TestSignalAndObservation(t *testing.T) {
	f := newFixture(t)
	installation, tool := f.installation().ID, f.order(anna, Tool, "mail-gateway").ID
	f.halted(f.approve(anna, tool, 15))
	f.halted(f.approve(anna, installation, 60))
	f.halted(f.approve(bert, installation, 60))
	f.signal(true)
	system := f.book.systemHalt(EvidenceMissing).ID
	f.back(installation, Return{Cause: ByHalt, Halt: system})
	f.phase(tool, Observation)

	f.signal(false)
	f.order(bert, Tool, "mail-gateway")
	f.phase(system, Observation)
}

// An anomaly brings a halt back that is about the same, and that of the installation.
func TestAnomaly(t *testing.T) {
	f := newFixture(t)
	tool, other := f.order(anna, Tool, "mail-gateway").ID, f.order(anna, Tool, "crm-gateway").ID
	installation := f.installation().ID
	for _, id := range []wire.ID{tool, other, installation} {
		f.halted(f.approve(anna, id, 60))
	}
	before := wire.At(f.now.Add(-time.Millisecond))
	f.halted(f.approve(bert, installation, 60))
	f.now = f.now.Add(time.Minute)

	f.apply(Command{Anomaly: &Anomaly{Found: before, Scope: Tool, Subject: "mail-gateway", Origin: origin()}})
	f.phase(tool, Observation)
	f.phase(installation, Observation)

	f.apply(Command{Anomaly: &Anomaly{Found: wire.At(f.now), Scope: Tool, Subject: "mail-gateway", Origin: origin()}})
	f.phase(tool, Active)
	f.phase(other, Observation)
	f.phase(installation, Active)
}
