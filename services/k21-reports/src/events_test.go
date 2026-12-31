// The other components on the event transport of a test: those whose events K21 follows, K17 with the
// requests of people, and K01, which hears of incidents.

package main

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/intake"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/api"
)

// speakers are the components whose events K21 follows, each with its contract.
var speakers = map[string]*contract.Contract{
	"k02": intake.Identity, "k04": intake.Registry, "k05": intake.Assistant, "k06": intake.Runtime,
	"k08": intake.Tests, "k09": intake.Knowledge, "k10": intake.Models, "k11": intake.Actions,
	"k12": intake.Learning, "k13": intake.Evidence, "k14": intake.Halts, "k15": intake.Quality,
	"k17": privacy.Events, "k20": intake.Guardians,
}

// news are the events of K21 that K01 follows.
var news = transport.Follow{Provider: api.Report, Subject: "mycelvion.k21.incidents"}

// traffic is the event transport with the other components on it.
type traffic struct {
	stage   *stage
	carrier *eventstest.Transport
	buses   map[string]*events.Bus
	office  *privacytest.K17

	mu    sync.Mutex
	heard []events.Event
}

// startWithEvents runs the unit with an event transport.
func startWithEvents(t *testing.T) (*stage, *traffic) {
	t.Helper()
	return startConfigured(t, "")
}

// startConfigured runs it with a configuration of its own, unless the text is empty.
func startConfigured(t *testing.T, configuration string) (*stage, *traffic) {
	t.Helper()
	kernel := trusttest.New(t)
	requests := transport.Follow{Provider: privacy.Events, Subject: privacy.Subject}
	units := []transport.Unit{
		{Workload: "k21", Publishes: api.Report, Follows: append(slices.Clone(intake.Follows), requests)},
		{Workload: "k01", Follows: []transport.Follow{news}},
	}
	for _, name := range slices.Sorted(maps.Keys(speakers)) {
		units = append(units, transport.Unit{Workload: name, Publishes: speakers[name]})
	}
	made := &traffic{buses: map[string]*events.Bus{}, carrier: eventstest.Start(t, kernel.Installation, units...)}
	made.office = privacytest.Start(t, kernel.Installation, made.carrier, "k21")
	settings := storetest.Settings(t, kernel.Installation)
	settings["TELEMETRY_INTERVAL"] = "1s"
	maps.Copy(settings, made.carrier.Settings())
	maps.Copy(settings, made.office.Settings())
	if configuration != "" {
		settings["CONFIGURATION_FILE"] = written(t, configuration)
	}
	made.stage = begin(t, kernel, settings)
	made.join("k01", nil, func(bus *events.Bus) error { return bus.Follow(news.Provider, news.Subject, made.hear) })
	return made.stage, made
}

// join connects another component.
func (r *traffic) join(name string, own *contract.Contract, then func(bus *events.Bus) error) {
	r.stage.t.Helper()
	connect := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, own)
		if err != nil {
			return err
		}
		r.buses[name] = bus
		return then(bus)
	}
	_, err := unittest.Run(r.stage.t, r.stage.Installation, name, r.carrier.Settings(), connect)
	if err != nil {
		r.stage.t.Fatal(err)
	}
}

// tell sends an event of a component.
func (r *traffic) tell(from, kind string, data map[string]any) {
	r.stage.t.Helper()
	if r.buses[from] == nil {
		r.join(from, speakers[from], func(*events.Bus) error { return nil })
	}
	bus := r.buses[from]
	event, err := bus.New(wire.NewID(), kind, data)
	if err != nil {
		r.stage.t.Fatal(err)
	}
	r.stage.wait("the transport takes "+kind, func() bool { return bus.Publish(r.stage.t.Context(), event) == nil })
}

// hear keeps an event that K01 got.
func (r *traffic) hear(_ context.Context, event events.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.heard = append(r.heard, event)
	return nil
}

// told returns the data of the events of a type that K01 got so far.
func (r *traffic) told(kind string) []map[string]any {
	r.stage.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var found []map[string]any
	for _, event := range r.heard {
		if event.Type != kind {
			continue
		}
		var data map[string]any
		if err := event.Decode(&data); err != nil {
			r.stage.t.Fatal(err)
		}
		found = append(found, data)
	}
	return found
}
