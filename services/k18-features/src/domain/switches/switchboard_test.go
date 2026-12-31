// Tests of the order of a change and of the evidence chain as the authority (K18 LLD part 2, 4.5).

package switches_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	voice   = "front.voice"
	agents  = "front.agents"
	absence = "people.manager-absence-read"
)

// on and off return the entry of a change.
func on(feature string, number int64, areas ...wire.Area) switches.Entry {
	return switches.Entry{Feature: feature, Areas: areas, Kind: switches.Activated, StateVersion: number}
}

func off(feature string, number int64, areas ...wire.Area) switches.Entry {
	return switches.Entry{Feature: feature, Areas: areas, Kind: switches.Deactivated, StateVersion: number}
}

func TestAReleaseAddsItsFeaturesOnce(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice, agents), stored, proven)
	for range 2 {
		run(t, board.Adopt(t.Context()), nil)
	}
	if got := stored.numbers(); !slices.Equal(got, []int64{1, 2}) || len(proven.entries) != 2 {
		t.Errorf("changes %v with %d entries", got, len(proven.entries))
	}
	for index, entry := range proven.entries {
		if entry.Kind != switches.Added || entry.StateVersion != int64(index)+1 || entry.CatalogueVersion != "0.4.0" {
			t.Errorf("entry %+v", entry)
		}
	}
	run(t, switches.New(release("0.5.0", voice, agents, absence), stored, proven).Adopt(t.Context()), nil)
	if last := proven.entries[len(proven.entries)-1]; len(proven.entries) != 3 || last.Feature != absence {
		t.Errorf("%d entries, the last is %+v", len(proven.entries), last)
	}
	if states := stored.states(); len(states) != 0 {
		t.Errorf("new features have a state: %v", states)
	}
}

func TestAnEntryWithoutConfirmationTakesEffectOnce(t *testing.T) {
	proven, stored := &chain{silent: true}, &store{}
	board := switches.New(release("0.4.0", voice, agents), stored, proven)
	run(t, board.Adopt(t.Context()), errLost)
	if len(stored.changes) != 0 {
		t.Fatalf("stored without a confirmation: %+v", stored.changes)
	}
	proven.silent = false
	run(t, board.Adopt(t.Context()), nil)
	run(t, board.Compare(t.Context()), nil)
	if got := stored.numbers(); !slices.Equal(got, []int64{1, 2}) || len(proven.entries) != 2 {
		t.Errorf("changes %v with %d entries", got, len(proven.entries))
	}
}

func TestTheChainBringsBackWhatIsLost(t *testing.T) {
	proven, stored := &chain{}, &store{}
	catalogue := release("0.4.0", voice, agents)
	run(t, switches.New(catalogue, stored, proven).Adopt(t.Context()), nil)
	now := time.Now()
	proven.add(on(voice, 3, "works", "trade"), now)
	proven.add(switches.Entry{Feature: voice, Areas: []wire.Area{"trade"}, Kind: "refused"}, now)
	proven.add(off(voice, 4, "trade"), now)
	expected := map[string]switches.State{voice + "@works": switches.On, voice + "@trade": switches.Off}

	run(t, switches.New(catalogue, stored, proven).Compare(t.Context()), nil)
	restored := &store{}
	run(t, switches.New(catalogue, restored, proven).Adopt(t.Context()), nil)
	for name, one := range map[string]*store{"behind": stored, "empty": restored} {
		if !maps.Equal(one.states(), expected) || !slices.Equal(one.numbers(), []int64{1, 2, 3, 4}) {
			t.Errorf("the state that was %s: %v, changes %v", name, one.states(), one.numbers())
		}
	}
	if len(proven.entries) != 5 {
		t.Errorf("%d entries, the restore wrote new ones", len(proven.entries))
	}
}

func TestAnEntryThatArrivesLateGetsAHigherNumber(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice), stored, proven)
	run(t, board.Adopt(t.Context()), nil)
	now := time.Now()
	proven.add(on(voice, 2, "works"), now)
	run(t, board.Compare(t.Context()), nil)
	// The writer of this one had given up before; its time is older, and its number is taken.
	proven.add(off(voice, 2, "works"), now.Add(-time.Minute))
	run(t, board.Compare(t.Context()), nil)
	got, states := stored.numbers(), stored.states()
	if !slices.Equal(got, []int64{1, 2, 3}) || states[voice+"@works"] != switches.Off {
		t.Errorf("changes %v, states %v", got, states)
	}
}

// The entry has the number of one that is stored already, but it is another entry.
func TestAChangeInANewEpochTakesEffect(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice), stored, proven)
	run(t, board.Adopt(t.Context()), nil)
	proven.add(on(voice, 2, "works"), time.Now())
	run(t, board.Compare(t.Context()), nil)
	proven.lose()
	proven.add(off(voice, 3, "works"), time.Now())
	for range 2 {
		run(t, board.Compare(t.Context()), nil)
	}
	got, states := stored.numbers(), stored.states()
	if !slices.Equal(got, []int64{1, 2, 3}) || states[voice+"@works"] != switches.Off {
		t.Errorf("changes %v, states %v", got, states)
	}
}

// An activation comes to light, e.g. from an epoch that nobody has read before, after the feature was switched
// off. The number of a change that comes later is higher, so it would switch the feature on again. The chain can
// even have lost the entry of the later change, which K18 has stored.
func TestAnActivationThatIsOverStaysWithoutEffect(t *testing.T) {
	for name, each := range map[string]struct {
		// later is the change that K18 knows.
		later switches.Entry
		// state is that of the feature in the areas works and trade.
		works, trade switches.State
	}{
		"off in one area":      {off(voice, 2, "works"), switches.Off, switches.On},
		"off in both":          {off(voice, 2, "trade", "works"), switches.Off, switches.Off},
		"new in a release":     {switches.Entry{Feature: voice, Kind: switches.Added, StateVersion: 2}, "", ""},
		"off for another one":  {off(agents, 2, "works", "trade"), switches.On, switches.On},
		"off somewhere else":   {off(voice, 2, "sales"), switches.On, switches.On},
		"on again in one area": {on(voice, 2, "works"), switches.On, switches.On},
	} {
		for left, what := range map[int]string{1: "lost", 2: "in the chain"} {
			proven, stored := &chain{}, &store{}
			proven.add(on(voice, 1, "works", "trade"), time.Now())
			proven.lose()
			stored.changes = []switches.Change{proven.add(each.later, time.Now())}
			stored.position.Version = 2
			proven.entries = proven.entries[:left]
			board := switches.New(release("0.4.0", voice, agents), stored, proven)
			for range 2 {
				run(t, board.Compare(t.Context()), nil)
			}
			states := stored.states()
			if states[voice+"@works"] != each.works || states[voice+"@trade"] != each.trade {
				t.Errorf("%s, %s: states %v", name, what, states)
			}
			if got := stored.numbers(); !slices.Equal(got, []int64{2, 3}) {
				t.Errorf("%s, %s: changes %v, the activation is not taken over once", name, what, got)
			}
		}
	}
}

func TestWhatAReleaseNoLongerHasIsSwitchedOff(t *testing.T) {
	proven, stored := &chain{}, &store{}
	run(t, switches.New(release("0.10.0", voice, agents), stored, proven).Adopt(t.Context()), nil)
	proven.add(on(voice, 3, "works", "trade"), time.Now())
	proven.add(on(agents, 4, "works"), time.Now())

	run(t, switches.New(release("0.9.0", agents), stored, proven).Adopt(t.Context()), nil)
	if len(proven.entries) != 4 || stored.position.Catalogue != "0.10.0" {
		t.Fatalf("an older release: %d entries, position %+v", len(proven.entries), stored.position)
	}
	run(t, switches.New(release("0.11.0", agents), stored, proven).Adopt(t.Context()), nil)
	last := proven.entries[len(proven.entries)-1]
	if len(proven.entries) != 5 || last.Kind != switches.Deactivated || last.Feature != voice ||
		!slices.Equal(last.Areas, []wire.Area{"works", "trade"}) {
		t.Errorf("%d entries, the last is %+v", len(proven.entries), last)
	}
	if stored.states()[agents+"@works"] != switches.On || !slices.Equal(stored.position.Known, []string{agents}) {
		t.Errorf("states %v, position %+v", stored.states(), stored.position)
	}
}
