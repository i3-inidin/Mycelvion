package announcements_test

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/announcements"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/deliver"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts/haltstest"
)

const patience = 20 * time.Second

// K02 hears everything that can happen to a halt in force: in the order of the changes, with their
// times, and only once although K14 repeats it.
func TestEveryEvent(t *testing.T) {
	installation := servicetest.New(t)
	carrier := eventstest.Start(t, installation,
		transport.Unit{Workload: "k14", Publishes: announcements.Contract},
		transport.Unit{Workload: "k02", Follows: []transport.Follow{
			{Provider: announcements.Contract, Subject: announcements.Subject},
		}})
	run := func(workload string, own *contract.Contract, use func(bus *events.Bus) error) {
		t.Helper()
		build := func(_ context.Context, base *unit.Base) error {
			bus, err := events.Connect(base, own)
			if err != nil {
				return err
			}
			return use(bus)
		}
		if _, err := unittest.Run(t, installation, workload, carrier.Settings(), build); err != nil {
			t.Fatal(err)
		}
	}
	_, changes := haltstest.Life(t)
	received := make(chan events.Event, 2*len(changes))
	run("k02", nil, func(bus *events.Bus) error {
		return bus.Follow(announcements.Contract, announcements.Subject,
			func(_ context.Context, event events.Event) error {
				received <- event
				return nil
			})
	})
	var announce deliver.Announce
	run("k14", announcements.Contract, func(bus *events.Bus) error {
		announce = announcements.At(bus)
		return nil
	})

	kinds := map[string]bool{}
	for _, change := range changes {
		publish(t, announce, change)
		publish(t, announce, change)
		select {
		case event := <-received:
			kinds[event.Type] = true
			if event.ID != change.ID || event.Type != change.Kind || !event.Time.Equal(change.At.Time) {
				t.Errorf("event %+v for the change %+v", event, change)
			}
		case <-time.After(patience):
			t.Fatalf("no event for the change %+v", change)
		}
	}
	if stored := carrier.Stored(t, "k14"); len(kinds) != 3 || stored != uint64(len(changes)) {
		t.Errorf("%d events of the kinds %v for %d changes", stored, kinds, len(changes))
	}
}

// publish publishes an event as soon as the transport is connected.
func publish(t *testing.T, announce deliver.Announce, change halts.Event) {
	t.Helper()
	var err error
	for end := time.Now().Add(patience); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if err = announce(t.Context(), change); err == nil {
			return
		}
	}
	t.Fatalf("%s is not published: %v", change.Kind, err)
}
