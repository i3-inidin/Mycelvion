// Tests of the events of the agent builder with a real event transport.

package main

import (
	"context"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/api"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

// follows are the events of K08 that the consumer of the tests gets.
var follows = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k08.runs"}, {Provider: api.Events, Subject: "mycelvion.k08.publishing"},
	{Provider: api.Events, Subject: "mycelvion.k08.revalidations"},
}

// startWithEvents runs the unit with an event transport and a consumer of its events.
func startWithEvents(t *testing.T) (*stage, *heard) {
	t.Helper()
	kernel, listener := trusttest.New(t), &heard{}
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k08", Publishes: api.Events, Follows: []transport.Follow{
			{Provider: registry.Events, Subject: registry.Admissions},
		}},
		transport.Unit{Workload: "k04", Publishes: registry.Events},
		transport.Unit{Workload: "k15", Follows: follows})
	made := begin(t, kernel, carrier.Settings())
	made.transport = carrier.Settings()
	if _, err := unittest.Run(t, kernel.Installation, "k15", carrier.Settings(), listener.follow); err != nil {
		t.Fatal(err)
	}
	return made, listener
}

// registry connects K04 with the event transport, and returns how it announces that an admission has changed.
func (s *stage) registry() func(data members) {
	s.t.Helper()
	var bus *events.Bus
	_, err := unittest.Run(s.t, s.Installation, "k04", s.transport,
		func(_ context.Context, base *unit.Base) (err error) {
			bus, err = events.Connect(base, registry.Events)
			return err
		})
	if err != nil {
		s.t.Fatal(err)
	}
	return func(data members) {
		s.t.Helper()
		event, err := bus.New(wire.NewID(), "k04.admission.changed", data)
		if err != nil {
			s.t.Fatal(err)
		}
		s.wait("the transport takes an event", func() bool { return bus.Publish(s.t.Context(), event) == nil })
	}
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

// of returns the events of a type so far.
func (h *heard) of(kind string) []events.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []events.Event
	for _, event := range h.events {
		if event.Type == kind {
			found = append(found, event)
		}
	}
	return found
}

func TestAVerdictIsAnnounced(t *testing.T) {
	t.Parallel()
	stage, listener := startWithEvents(t)
	stage.runtime.Play("searches", lookup)
	draft := stage.testable(members{"cases": []members{searches()}})
	var begun runs.Run
	stage.must(tries(draft.ID, "searches"), &begun)
	run := stage.ends(begun.ID)
	stage.wait("the event", func() bool { return len(listener.of("k08.test-run.completed")) == 1 })
	event := listener.of("k08.test-run.completed")[0]
	var told struct {
		Run      wire.ID          `json:"test_run"`
		Entry    wire.ID          `json:"entry"`
		Subject  string           `json:"subject"`
		Reason   runs.Reason      `json:"reason"`
		Result   runs.State       `json:"result"`
		Score    float64          `json:"should_score"`
		Cost     float64          `json:"cost_cents"`
		Evidence wire.EvidenceRef `json:"evidence"`
	}
	if err := event.Decode(&told); err != nil {
		t.Fatal(err)
	}
	if told.Run != run.ID || told.Entry != draft.Entry || told.Subject != run.Subject || told.Reason != runs.Author ||
		told.Result != runs.Passed || told.Score != 1 || told.Cost != 1.5 || told.Evidence != *run.Evidence {
		t.Errorf("event %s %+v about %+v", event.Type, told, run)
	}
}
