// The events around the unit in the tests: a consumer of its own, and components that publish what it
// follows.

package main

import (
	"context"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/incidents"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/testruns"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/api"
)

// startWithEvents runs the unit with an event transport and a consumer of its events. K08 and K21 can
// publish theirs.
func startWithEvents(t *testing.T) (*stage, *heard) {
	t.Helper()
	kernel, listener := trusttest.New(t), &heard{}
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k04", Publishes: api.Events, Follows: []transport.Follow{
			{Provider: testruns.Events, Subject: testruns.Revalidations},
			{Provider: incidents.Contract, Subject: incidents.Subject},
		}},
		transport.Unit{Workload: "k03", Follows: follows},
		transport.Unit{Workload: "k08", Publishes: testruns.Events},
		transport.Unit{Workload: "k21", Publishes: incidents.Contract})
	made := begin(t, kernel, carrier.Settings())
	made.transport = carrier.Settings()
	if _, err := unittest.Run(t, kernel.Installation, "k03", carrier.Settings(), listener.follow); err != nil {
		t.Fatal(err)
	}
	return made, listener
}

// speaker connects a component that publishes events of its contract, and returns how it does that.
func (s *stage) speaker(workload string, own *contract.Contract) func(kind string, data map[string]any) {
	s.t.Helper()
	var bus *events.Bus
	_, err := unittest.Run(s.t, s.Installation, workload, s.transport,
		func(_ context.Context, base *unit.Base) (err error) {
			bus, err = events.Connect(base, own)
			return err
		})
	if err != nil {
		s.t.Fatal(err)
	}
	return func(kind string, data map[string]any) {
		s.t.Helper()
		event, err := bus.New(wire.NewID(), kind, data)
		if err != nil {
			s.t.Fatal(err)
		}
		s.wait("the transport takes "+kind, func() bool { return bus.Publish(s.t.Context(), event) == nil })
	}
}

// follows are the events of K04 that the consumer of the tests gets.
var follows = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k04.entries"},
	{Provider: api.Events, Subject: "mycelvion.k04.admissions"},
}

// heard keeps the events a consumer got.
type heard struct {
	mu     sync.Mutex
	events []events.Event
}

// follow connects the consumer.
func (h *heard) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	for _, one := range follows {
		if err := bus.Follow(one.Provider, one.Subject, h.add); err != nil {
			return err
		}
	}
	return nil
}

// add handles an event.
func (h *heard) add(_ context.Context, event events.Event) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, event)
	return nil
}

// data returns the data of the events of a type so far.
func (h *heard) data(t *testing.T, kind string) []map[string]any {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []map[string]any
	for _, event := range h.events {
		if event.Type != kind {
			continue
		}
		var data map[string]any
		if err := event.Decode(&data); err != nil {
			t.Fatal(err)
		}
		found = append(found, data)
	}
	return found
}
