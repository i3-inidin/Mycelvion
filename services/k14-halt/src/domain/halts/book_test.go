package halts

import (
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// A new cluster has no halts, and it is formed once.
func TestFirstStart(t *testing.T) {
	f := newFixture(t)
	state := f.book.State(wire.At(f.now))
	if len(state.Halts) != 0 || state.EvidenceChain != "ok" || state.Version != f.now.UnixMilli() {
		t.Errorf("state %+v", state)
	}
	f.now = f.now.Add(time.Hour)
	f.apply(Command{Found: &Found{AfterLoss: true, ID: wire.NewID(), Origin: origin()}})
	if again := f.book.State(wire.At(f.now)); len(again.Halts) != 0 || again.Version != state.Version {
		t.Errorf("formed again: %+v", again)
	}
}

// After the loss of all data nobody knows what was halted, so everything is.
func TestAfterLoss(t *testing.T) {
	f := &fixture{T: t, now: time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)}
	f.apply(Command{Found: &Found{AfterLoss: true, ID: wire.NewID(), Revoke: true, Origin: origin()}})
	halts := f.book.State(wire.At(f.now)).Halts
	if len(halts) != 1 || halts[0].Scope != Installation || halts[0].Effect != Stop ||
		halts[0].Reason.Code != StateLost {
		t.Fatalf("halts %+v", halts)
	}
	entry := f.left([]string{"k14.halt active"}, []string{eventHalted})[0]
	if entry.Principal != Itself || entry.Halt.Authority != ByWatcher {
		t.Errorf("entry %+v", entry)
	}
	f.halted(f.approve(anna, halts[0].ID, 60))
	f.phase(halts[0].ID, Active)
	f.halted(f.approve(bert, halts[0].ID, 60))
	f.phase(halts[0].ID, Observation)
}

// The version grows with every change of what is in force, and only then.
func TestVersion(t *testing.T) {
	f := newFixture(t)
	last := f.book.Version
	changed := func(want bool, what string) {
		t.Helper()
		if grown := f.book.Version > last; grown != want {
			t.Errorf("%s: version grown: %v", what, grown)
		}
		last = f.book.Version
	}
	halt := f.order(anna, Tool, "mail-gateway")
	changed(true, "halt")
	pending := f.order(anna, Installation, "")
	changed(false, "waits for a second person")
	f.halted(f.apply(Command{Confirm: &Confirm{
		Halt: pending.ID, Revision: pending.Revision, Cause: cause(bert),
	}}))
	changed(true, "confirmed")
	f.approve(anna, halt.ID, 15)
	changed(true, "released")
	f.approve(anna, pending.ID, 60)
	changed(false, "release waits for a second person")
	f.later(16 * time.Minute)
	changed(true, "over")
}

// A clock that is behind does not bring the book back in time.
func TestTimeOnlyGrows(t *testing.T) {
	f := newFixture(t)
	first := f.order(anna, Tool, "mail-gateway")
	f.now = f.now.Add(-time.Minute)
	second := f.order(anna, Tool, "crm-gateway")
	if second.Created.Before(first.Created.Time) {
		t.Errorf("created %s after %s", second.Created, first.Created)
	}
}

// Halts that are over are kept for a time, and only a number of them.
func TestForget(t *testing.T) {
	f := newFixture(t)
	first := f.order(anna, Tool, "mail-gateway")
	f.approve(anna, first.ID, 15)
	f.later(15 * time.Minute)
	f.phase(first.ID, Released)
	f.later(keptFor - time.Minute)
	f.phase(first.ID, Released)
	f.later(time.Minute)
	if _, known := f.book.Halt(first.ID); known {
		t.Error("the halt is kept for too long")
	}
	for range keptOver + 2 {
		f.book.Records = append(f.book.Records, &Record{Halt: Halt{
			ID: wire.NewID(), Scope: Tool, Target: "mail-gateway", State: Released,
			Authors: []wire.Pseudonym{anna}, Released: wire.At(f.now),
		}, Origin: origin()})
	}
	oldest, kept := f.book.Records[1].ID, f.book.Records[2].ID
	f.later(time.Second)
	if _, known := f.book.Halt(oldest); known || len(f.book.Records) != keptOver {
		t.Errorf("%d halts are kept", len(f.book.Records))
	}
	if _, known := f.book.Halt(kept); !known {
		t.Error("a halt is missing that should be kept")
	}
}

// What is due shows without a command, so that the leader knows when to write one.
func TestDue(t *testing.T) {
	f := newFixture(t)
	if f.book.Due(f.now.Add(keptFor)) {
		t.Error("something is due in an empty book")
	}
	f.order(anna, Installation, "")
	if f.book.Due(f.now.Add(secondPerson - time.Millisecond)) {
		t.Error("due before the time for the second person is over")
	}
	if !f.book.Due(f.now.Add(secondPerson)) {
		t.Error("not due when the time for the second person is over")
	}
}

// Components see what is halted, and nothing about the people behind it.
func TestState(t *testing.T) {
	f := newFixture(t)
	f.order(anna, Installation, "")
	halt := f.order(anna, Agent, agent)
	state := f.book.State(wire.At(f.now))
	if len(state.Halts) != 1 || state.Halts[0].ID != halt.ID || state.Halts[0].Effect != Stop {
		t.Fatalf("state %+v", state)
	}
	for _, hidden := range []string{string(anna), halt.Reason.Text} {
		if text := f.encode(state); strings.Contains(text, hidden) {
			t.Errorf("the state contains %q: %s", hidden, text)
		}
	}
	f.approve(anna, halt.ID, 15)
	watched := f.book.State(wire.At(f.now)).Halts[0]
	if watched.State != Observation || watched.Effect != ReadOnly || watched.ObservationUntil.IsZero() {
		t.Errorf("in observation %+v", watched)
	}
}

// People get the newest halts first, in one phase or in all.
func TestHalts(t *testing.T) {
	f := newFixture(t)
	first := f.order(anna, Tool, "mail-gateway")
	second := f.order(anna, Tool, "crm-gateway")
	f.approve(anna, first.ID, 15)
	if all := f.book.Halts("", 10); len(all) != 2 || all[0].ID != second.ID {
		t.Errorf("all: %+v", all)
	}
	if active := f.book.Halts(Active, 10); len(active) != 1 || active[0].ID != second.ID {
		t.Errorf("active: %+v", active)
	}
	if one := f.book.Halts("", 1); len(one) != 1 {
		t.Errorf("one: %+v", one)
	}
}

// What waits for a second person counts until that person agrees or the time is over.
func TestWaiting(t *testing.T) {
	f := newFixture(t)
	expect := func(when string, want Waiting) {
		t.Helper()
		if found := f.book.Waiting(); found != want {
			t.Errorf("%s: %+v, want %+v", when, found, want)
		}
	}
	id := f.order(anna, Tool, "mail-gateway").ID
	f.approve(anna, id, 15)
	expect("nothing needs two people", Waiting{})
	f.order(anna, Installation, "")
	expect("one has ordered", Waiting{Halts: 1})
	f.later(secondPerson)
	expect("nobody has confirmed", Waiting{})
	id = f.installation().ID
	expect("two have ordered", Waiting{})
	f.approve(anna, id, 60)
	expect("one has released", Waiting{Releases: 1})
	f.approve(bert, id, 60)
	expect("two have released", Waiting{})
}
