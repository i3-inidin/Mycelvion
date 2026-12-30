// Tests with a real event transport: what K02 reports takes effect at once and not after ten seconds.

package main

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
)

// atOnce is much less than the ten seconds for which facts are used without an event.
const atOnce = 4 * time.Second

// watched is what the unit hears of K02.
var watched = []transport.Follow{
	{Provider: identity.Events, Subject: identity.Persons},
	{Provider: identity.Events, Subject: identity.Revocations},
}

func TestReportedChangeTakesEffectAtOnce(t *testing.T) {
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k02", Publishes: identity.Events},
		transport.Unit{Workload: "k03", Publishes: api.Events, Watches: watched})
	stage := start(t, kernel, carrier.Settings())
	var reports *events.Bus
	_, err := unittest.Run(t, kernel.Installation, "k02", carrier.Settings(),
		func(_ context.Context, base *unit.Base) (err error) {
			reports, err = events.Connect(base, identity.Events)
			return err
		})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(patience); len(stage.unit.Report().Notices) > 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("the unit has no event transport: %v", stage.unit.Report().Notices)
		}
	}
	asks := stage.asks(anna)
	allowed := func() bool {
		decided, err := asks.Decide(under(t, answering), decision.Question{
			Action: "read", Resource: document("doc-1", "g-team"),
		})
		if err != nil {
			t.Fatal(err)
		}
		return decided.Allowed()
	}
	proof := wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("entry"))}
	for _, change := range []struct {
		member  string
		value   any
		event   string
		data    map[string]any
		allowed bool
	}{
		{"state", "suspended", "k02.person.changed", map[string]any{
			"person": anna, "state": "suspended", "evidence": proof,
		}, false},
		{"state", "active", "k02.person.changed", map[string]any{
			"person": anna, "state": "active", "evidence": proof,
		}, true},
		{"revoked_before", wire.Now(), "k02.revocation", map[string]any{
			"kind": "principal", "id": anna, "revoked_before": wire.Now(),
		}, false},
	} {
		if allowed() == change.allowed {
			t.Fatalf("%s: the answer is the same before the change", change.event)
		}
		stage.directory.change(anna, change.member, change.value)
		reported := time.Now()
		publish(t, reports, change.event, change.data)
		for allowed() != change.allowed {
			if time.Since(reported) > atOnce {
				t.Fatalf("%s has no effect after %s", change.event, atOnce)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// publish sends an event as soon as the transport takes it.
func publish(t *testing.T, bus *events.Bus, kind string, data any) {
	t.Helper()
	event, err := bus.New(wire.NewID(), kind, data)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
		if err = bus.Publish(t.Context(), event); err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%s is not published: %v", kind, err)
		}
	}
}
