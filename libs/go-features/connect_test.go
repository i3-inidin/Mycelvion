// Tests of the connection of a unit, with the stand-in for K18 and a real event transport.

package features_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-features/featurestest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
)

const (
	agents = "front.agents"
	// patience is shorter than the pause between two questions: what happens in it comes from an event.
	patience = 15 * time.Second
)

// watching is a unit that enforces features, with its rights on the event transport.
var watching = transport.Unit{Workload: "k06", Watches: []transport.Follow{features.Watched}}

// enforcing is what a unit under test keeps.
type enforcing struct {
	front  *features.Switch
	health *unit.Health
}

// run starts a unit that enforces features and returns the error that ended its start.
func run(
	t *testing.T, installation *servicetest.Installation, workload string, settings ...map[string]string,
) (*enforcing, error) {
	t.Helper()
	all := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	for _, each := range settings {
		maps.Copy(all, each)
	}
	made := &enforcing{}
	_, err := unittest.Run(t, installation, workload, all, func(_ context.Context, base *unit.Base) error {
		made.health = base.Health
		bus, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		follower, err := features.Connect(base, bus)
		if err != nil {
			return err
		}
		made.front, err = follower.Switch(agents)
		return err
	})
	return made, err
}

// lacks reports whether the health report has a notice about something: "features" while the state is
// unknown, "events" without a connection to the transport.
func (e *enforcing) lacks(what string) bool {
	return slices.ContainsFunc(e.health.Report().Notices, func(notice string) bool {
		return strings.HasPrefix(notice, what+": ")
	})
}

// eventually waits until something is the case.
func eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not there: %s", what)
		}
	}
}

func TestAUnitLearnsOfAChangeAtOnce(t *testing.T) {
	installation := servicetest.New(t)
	carrier := eventstest.Start(t, installation, featurestest.Publisher, watching)
	k18 := featurestest.New(t, installation)
	k18.Announce(carrier)
	k18.On(agents, "support")
	made, err := run(t, installation, "k06", carrier.Settings(), k18.Settings())
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "the state from before the start", func() bool { return made.front.On("support") })
	if made.front.On("sales") || made.lacks("features") {
		t.Errorf("notices %q", made.health.Report().Notices)
	}
	eventually(t, "a connection to the events", func() bool { return !made.lacks("events") })
	k18.On(agents, "sales")
	eventually(t, "the feature that was switched on", func() bool { return made.front.On("sales") })
	k18.Off(agents, "support")
	eventually(t, "the feature that was switched off", func() bool { return !made.front.On("support") })
}

func TestAUnitWorksWithoutTheState(t *testing.T) {
	installation := servicetest.New(t)
	k18 := featurestest.New(t, installation)
	k18.On(agents, "sales")
	k18.Fail("halted.provider")
	made, err := run(t, installation, "k06", k18.Settings())
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "a unit that is ready", func() bool { return made.health.Report().Ready })
	if !made.lacks("features") || made.front.On("sales") {
		t.Errorf("notices %q", made.health.Report().Notices)
	}
	k18.Fail("")
	eventually(t, "the state after the halt", func() bool { return made.front.On("sales") && !made.lacks("features") })
}

func TestAMistakeEndsTheStart(t *testing.T) {
	installation := servicetest.New(t)
	_, err := run(t, installation, "k06")
	if err == nil || !strings.Contains(err.Error(), "K18_FEATURES_ADDRESS") {
		t.Errorf("without the address of k18: %v", err)
	}
	_, err = run(t, installation, "k05", featurestest.New(t, installation).Settings())
	if err == nil || !strings.Contains(err.Error(), "k05 enforces") {
		t.Errorf("a component that enforces nothing: %v", err)
	}
}
