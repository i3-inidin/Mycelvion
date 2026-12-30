package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/adapters/measurements/storetest"
	"github.com/i3-inidin/Mycelvion/services/k15-anomaly/src/api"
)

const (
	subject  = "mycelvion.k15.findings"
	usual    = "a-01hv5w7q3k8y2m4n6r9t0b1c2d"
	unusual  = "a-01hv5w7q3k8y2m4n6r9t0b1c2e"
	denied   = "k11.forbidden.denied"
	patience = 30 * time.Second
)

// fill gives the store three days and an hour: one agent is refused as often as always, another one has
// never been refused before.
func fill(t *testing.T) *storetest.Store {
	store, now := storetest.Start(t), time.Now()
	total := 0
	for day := 3; day >= 0; day-- {
		moment := now.Add(-time.Duration(day) * 24 * time.Hour)
		store.Report(moment.Add(-70*time.Minute), "k11",
			storetest.Ready(), storetest.Refusals(usual, "", "", denied, total))
		total += 30 + day
		numbers := []storetest.Number{storetest.Ready(), storetest.Refusals(usual, "", "", denied, total)}
		if day == 0 {
			numbers = append(numbers, storetest.Refusals(unusual, "", "", denied, 25))
		}
		store.Report(moment.Add(-10*time.Minute), "k11", numbers...)
	}
	return store
}

// The whole unit with the store, a companion before it, and the event transport.
func TestAnUnusualAgentIsReportedOnce(t *testing.T) {
	kernel := trusttest.New(t)
	bus := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k15-anomaly", Publishes: api.Events},
		transport.Unit{Workload: "k21", Follows: []transport.Follow{{Provider: api.Events, Subject: subject}}})
	received := make(chan events.Event, 10)
	follow := func(_ context.Context, base *unit.Base) error {
		connected, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		return connected.Follow(api.Events, subject, func(_ context.Context, event events.Event) error {
			received <- event
			return nil
		})
	}
	if _, err := unittest.Run(t, kernel.Installation, "k21", bus.Settings(), follow); err != nil {
		t.Fatal(err)
	}
	settings := bus.Settings()
	settings["K15_METRICS_ADDRESS"] = kernel.Program(store, fill(t).Address, "k15-anomaly")
	settings["ANOMALY_PAUSE"], settings["TELEMETRY_INTERVAL"] = "1s", "1s"
	started := kernel.Start(component(), settings)
	started.Address()

	select {
	case event := <-received:
		said := string(event.Data)
		for _, part := range []string{
			`"dimension":"agent"`, `"subject":"` + unusual + `"`, `"metric":"refused"`, `"code":"` + denied + `"`,
			`"value":25`, `"baseline":0`, `"z":25`, `"window":"PT60M"`,
		} {
			if event.Type != "k15.anomaly" || !strings.Contains(said, part) {
				t.Errorf("the event %s has no %s: %s", event.Type, part, said)
			}
		}
	case <-time.After(patience):
		t.Fatalf("no event; the unit says %+v", started.Report())
	}
	kernel.Collector.Await(t, "k15-anomaly", `"mycelvion.k15.baseline.days"`, `"mycelvion.k15.anomalies.found"`,
		`"asInt":"1"`, "anomaly found")
	if err := started.Stop(); err != nil {
		t.Error(err)
	}
	if len(received) > 0 {
		t.Errorf("another event: %s", (<-received).Data)
	}
}

func TestAStoreThatIsAwayIsNoticed(t *testing.T) {
	kernel := trusttest.New(t)
	started := kernel.Start(component(), map[string]string{
		"EVENTS_ADDRESS": "127.0.0.1:1", "K15_METRICS_ADDRESS": "https://127.0.0.1:1",
	})
	started.Address()
	for end := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		noticed := strings.Join(started.Report().Notices, "\n")
		if strings.Contains(noticed, "comparison") && strings.Contains(noticed, "k15-metrics") {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the unit says only: %s", noticed)
		}
	}
}

func TestMissingSettingsEndTheStart(t *testing.T) {
	err := trusttest.New(t).Start(component(), map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}).Wait()
	if err == nil || !strings.Contains(err.Error(), "MYCELVION_K15_K15_METRICS_ADDRESS") {
		t.Errorf("the unit ends with %v", err)
	}
}
