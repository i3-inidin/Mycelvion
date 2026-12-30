// What the others hear from the unit.

package main

import (
	"context"
	"maps"
	"testing"
	"time"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k13-checkpoint/src/api"
)

// subjects are those of k13.events.v1.
var subjects = []string{"mycelvion.k13.state", "mycelvion.k13.checkpoints"}

// listen starts a unit in the place of K14 and returns what it hears.
func (s *stage) listen(to *eventstest.Transport) <-chan string {
	s.t.Helper()
	heard := make(chan string, 1000)
	build := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, nil)
		if err != nil {
			return err
		}
		for _, subject := range subjects {
			err := bus.Watch(api.Events, subject, func(event events.Event) {
				data, err := wire.CanonicalJSON(event.Data)
				if err != nil {
					data = []byte(err.Error())
				}
				heard <- event.Type + " " + string(data)
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := unittest.Run(s.t, s.kernel.Installation, "k14", to.Settings(), build); err != nil {
		s.t.Fatal(err)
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

func TestATreeThatWasCutHaltsTheInstallation(t *testing.T) {
	unit := prepare(t)
	follows := make([]transport.Follow, len(subjects))
	for index, subject := range subjects {
		follows[index] = transport.Follow{Provider: api.Events, Subject: subject}
	}
	carrier := eventstest.Start(t, unit.kernel.Installation,
		transport.Unit{Workload: workload, Publishes: api.Events},
		transport.Unit{Workload: "k14", Watches: follows})
	maps.Copy(unit.settings, carrier.Settings())
	unit.asks(t)
	heard := unit.listen(carrier)
	unit.run()
	unit.waitFor(3)
	hears(t, heard, `k13.timestamp.received {"added_later":false,"epoch":1,"provider":"127.0.0.1","size":3,`+
		`"time":"2026-12-30T12:00:00.000Z"}`)

	cut := testonly.New(rfc6962.DefaultHasher)
	cut.AppendData([]byte("0"), []byte("1"))
	whole := unit.k13.swap(cut)
	hears(t, heard, `k13.halted {"reason":"consistency"}`)
	unit.becomes("halted", 3)
	if report := unit.Report(); !report.Ready || len(report.Notices) != 1 {
		t.Errorf("report %+v", report)
	}

	unit.k13.swap(whole)
	unit.k13.grow(1)
	hears(t, heard, `k13.checkpoint.created {"epoch":1,"root":"`+string(hashOf(whole.Hash()))+`","size":4}`)
	unit.becomes("ready", 4)
}
