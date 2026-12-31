// The other components, as far as they hear the events of K09 over a real event transport.

package knowledgetest

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// patience bounds how long a test waits for something that has to come.
	patience = 20 * time.Second
	// follower is the component that follows the events of K09 in the tests.
	follower = "k12"
)

// Listener is K12, which follows events of K09, and whoever has events that K09 follows.
type Listener struct {
	// Settings are those with which the unit under test reaches the event transport.
	Settings map[string]string

	installation *servicetest.Installation
	heard        chan events.Event
}

// Listen runs the event transport for a unit of K09, and K12, which follows the given subjects of what the
// unit publishes.
func Listen(
	t *testing.T, installation *servicetest.Installation, under transport.Unit, subjects ...string,
) *Listener {
	t.Helper()
	follows := make([]transport.Follow, len(subjects))
	for index, subject := range subjects {
		follows[index] = transport.Follow{Provider: under.Publishes, Subject: subject}
	}
	others := map[string]transport.Unit{}
	for _, each := range under.Follows {
		name := each.Provider.Component()
		others[name] = transport.Unit{Workload: name, Publishes: each.Provider}
	}
	units := []transport.Unit{under, {Workload: follower, Follows: follows}}
	carrier := eventstest.Start(t, installation, slices.AppendSeq(units, maps.Values(others))...)
	listener := &Listener{
		Settings: carrier.Settings(), installation: installation, heard: make(chan events.Event, 100),
	}
	connect := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, nil)
		for _, follow := range follows {
			if err == nil {
				err = bus.Follow(follow.Provider, follow.Subject, listener.hear)
			}
		}
		return err
	}
	if _, err := unittest.Run(t, installation, follower, carrier.Settings(), connect); err != nil {
		t.Fatal(err)
	}
	return listener
}

// hear takes an event.
func (l *Listener) hear(_ context.Context, event events.Event) error {
	l.heard <- event
	return nil
}

// Tell publishes an event of another component that the unit under test follows.
func (l *Listener) Tell(t *testing.T, from *contract.Contract, kind string, data any) {
	t.Helper()
	var bus *events.Bus
	connect := func(_ context.Context, base *unit.Base) (err error) {
		bus, err = events.Connect(base, from)
		return err
	}
	if _, err := unittest.Run(t, l.installation, from.Component(), l.Settings, connect); err != nil {
		t.Fatal(err)
	}
	event, err := bus.New(wire.NewID(), kind, data)
	if err == nil {
		err = bus.Publish(t.Context(), event)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Expect waits for the next event, which must be of a type, and reads its data.
func (l *Listener) Expect(t *testing.T, kind string, data any) {
	t.Helper()
	select {
	case event := <-l.heard:
		if event.Type != kind {
			t.Fatalf("event %s, expected %s", event.Type, kind)
		}
		if err := json.Unmarshal(event.Data, data); err != nil {
			t.Fatal(err)
		}
	case <-time.After(patience):
		t.Fatalf("no event %s", kind)
	}
}

// Await waits until something is there.
func Await(t *testing.T, name string, there func() bool) {
	t.Helper()
	for end := time.Now().Add(patience); !there(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s does not come", name)
		}
	}
}
