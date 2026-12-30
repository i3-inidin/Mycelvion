// What K14 hears from the unit, and what it gets when it asks.

package main

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/services/k13-acceptor/src/api"
)

// signals is the subject on which K14 hears from K13.
const signals = "mycelvion.k13.state"

// listen starts a unit in the place of K14 and returns what it hears.
func (a *acceptor) listen(to *eventstest.Transport) <-chan string {
	a.t.Helper()
	heard := make(chan string, 1000)
	build := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		return bus.Watch(api.Events, signals, func(event events.Event) {
			heard <- event.Type + " " + string(event.Data)
		})
	}
	if _, err := unittest.Run(a.t, a.kernel.Installation, "k14", to.Settings(), build); err != nil {
		a.t.Fatal(err)
	}
	return heard
}

// hears waits for an event.
func hears(t *testing.T, heard <-chan string, wanted string) {
	t.Helper()
	var last string
	for limit := time.After(patience); ; {
		select {
		case last = <-heard:
			if last == wanted {
				return
			}
		case <-limit:
			t.Fatalf("not heard: %s; last heard: %s", wanted, last)
		}
	}
}

func TestK14HearsWhetherEntriesAreTaken(t *testing.T) {
	k13 := prepare(t)
	carrier := eventstest.Start(t, k13.kernel.Installation,
		transport.Unit{Workload: workload, Publishes: api.Events},
		transport.Unit{Workload: "k14", Watches: []transport.Follow{{Provider: api.Events, Subject: signals}}})
	maps.Copy(k13.settings, carrier.Settings())
	heard := k13.listen(carrier)
	k13.run()
	k13.Address()
	k13.three(servicetest.Run(t), "first")
	hears(t, heard, `k13.heartbeat {"acceptor":"ready","size":3}`)
	storetest.Outage(t, func() {
		hears(t, heard, `k13.halted {"reason":"log"}`)
		hears(t, heard, `k13.heartbeat {"acceptor":"halted","size":3}`)
		k13.healthIs(state{"halted", "degraded", 1, 3})
	})
	hears(t, heard, `k13.heartbeat {"acceptor":"ready","size":3}`)
	k13.healthIs(state{"ready", "ready", 1, 3})
}

// state is Health in the contract.
type state struct {
	Acceptor string `json:"acceptor"`
	Log      string `json:"log"`
	Epoch    uint64 `json:"epoch"`
	Size     uint64 `json:"size"`
}

// healthIs asks the unit how it is, as K14 does when it hears nothing.
func (a *acceptor) healthIs(expected state) {
	a.t.Helper()
	var answer state
	_, err := a.client("k14", nil).Call(servicetest.Run(a.t), "health", client.Input{}, &answer)
	if err != nil || answer != expected {
		a.t.Errorf("health %+v, %v", answer, err)
	}
}
