// Tests of what people do with the switches (K18 LLD part 2, 4.2).

package switches_test

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	dora = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	emil = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
)

// deactivation returns the order of a person.
func deactivation(by wire.Pseudonym, areas ...wire.Area) switches.Order {
	return switches.Order{Feature: voice, Areas: areas, Person: by, Reason: "nobody wants calls, says " + string(by)}
}

func TestAnAreaIsSwitchedOffOnce(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice), stored, proven)
	run(t, board.Adopt(t.Context()), nil)
	proven.add(on(voice, 2, "works", "trade"), time.Now())
	people := switches.NewAdministration(board, stored, &seal{}, api.Catalogue, false)

	_, err := people.Deactivate(t.Context(), deactivation(dora, "works"))
	run(t, err, nil)
	made, err := people.Deactivate(t.Context(), deactivation(emil, "works", "trade", "office"))
	run(t, err, nil)
	by := map[wire.Area]wire.Pseudonym{}
	for _, record := range made {
		by[record.Area] = record.ChangedBy
		if record.State != switches.Off || record.Reason != deactivation(record.ChangedBy).Reason {
			t.Errorf("record %+v", record)
		}
	}
	if !maps.Equal(by, map[wire.Area]wire.Pseudonym{"works": dora, "trade": emil, "office": emil}) {
		t.Errorf("switched off by %v", by)
	}
	last := proven.entries[len(proven.entries)-1]
	if len(proven.entries) != 4 || !slices.Equal(last.Areas, []wire.Area{"trade", "office"}) ||
		last.ReasonHash != wire.SHA256([]byte(deactivation(emil).Reason)) {
		t.Errorf("%d entries, the last is %+v", len(proven.entries), last)
	}
	_, err = people.Deactivate(t.Context(), deactivation(dora, "trade"))
	run(t, err, nil)
	if len(proven.entries) != 4 {
		t.Errorf("%d entries, although everything was off already", len(proven.entries))
	}
}

func TestWhatPeopleSeeOfAFeature(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice, agents), stored, proven)
	people := switches.NewAdministration(board, stored, &seal{}, api.Catalogue, false)
	proven.add(on(voice, 1, "works"), time.Now())
	_, err := people.Deactivate(t.Context(), deactivation(dora, "works"))
	run(t, err, nil)

	states, err := people.States(t.Context(), []string{voice, agents}, "works")
	run(t, err, nil)
	if len(states) != 1 || states[0].State != switches.Off || states[0].Reason == "" {
		t.Errorf("states %+v", states)
	}
	history, err := people.History(t.Context(), voice, "works")
	run(t, err, nil)
	if len(history) != 2 || history[0].Version != 2 || history[1].State != switches.On || history[1].Reason != "" {
		t.Errorf("history %+v", history)
	}
}

func TestNothingChangesWithoutProofOrSeal(t *testing.T) {
	proven, stored := &chain{}, &store{}
	board := switches.New(release("0.4.0", voice), stored, proven)
	keys := &seal{missing: true}
	people := switches.NewAdministration(board, stored, keys, api.Catalogue, false)
	_, err := people.Deactivate(t.Context(), deactivation(dora, "works"))
	run(t, err, errLost)
	keys.missing, proven.silent = false, true
	_, err = people.Deactivate(t.Context(), deactivation(dora, "works"))
	run(t, err, errLost)
	if len(stored.changes) != 0 {
		t.Errorf("changes %+v", stored.changes)
	}
}
