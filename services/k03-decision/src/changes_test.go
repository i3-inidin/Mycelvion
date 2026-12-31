// Tests with a real event transport: what K02 and K04 report takes effect at once, and not only when the
// facts are too old.

package main

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
)

// atOnce is much less than the ten seconds for which facts are used without an event.
const atOnce = 4 * time.Second

// watched is what the unit hears of K02, K04 and K18.
var watched = []transport.Follow{
	{Provider: identity.Events, Subject: identity.Persons},
	{Provider: identity.Events, Subject: identity.Revocations},
	{Provider: registry.Events, Subject: registry.Changes},
	features.Watched,
}

// proof stands for the entry in the evidence chain that every event names.
var proof = wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte("entry"))}

// listening runs the unit with an event transport on which another component reports.
func listening(t *testing.T, reporter string, published *contract.Contract) (*stage, *events.Bus) {
	t.Helper()
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: reporter, Publishes: published},
		transport.Unit{Workload: "k03", Publishes: api.Events, Watches: watched})
	stage := start(t, kernel, carrier.Settings())
	var reports *events.Bus
	_, err := unittest.Run(t, kernel.Installation, reporter, carrier.Settings(),
		func(_ context.Context, base *unit.Base) (err error) {
			reports, err = events.Connect(base, published)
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
	return stage, reports
}

// soon waits until something that was just reported has its effect.
func soon(t *testing.T, event string, done func() bool) {
	t.Helper()
	for reported := time.Now(); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Since(reported) > atOnce {
			t.Fatalf("%s has no effect after %s", event, atOnce)
		}
	}
}

func TestReportedChangeTakesEffectAtOnce(t *testing.T) {
	stage, reports := listening(t, "k02", identity.Events)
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
		publish(t, reports, change.event, change.data)
		soon(t, change.event, func() bool { return allowed() == change.allowed })
	}
}

func TestReportedAdmissionTakesEffectAtOnce(t *testing.T) {
	stage, reports := listening(t, "k04", registry.Events)
	if !stage.uses(large) {
		t.Fatal("the model is not admitted at first")
	}
	stage.register.admit(large)
	if !stage.uses(large) {
		t.Fatal("the unit asks K04 for every question")
	}
	publish(t, reports, "k04.admission.changed", map[string]any{
		"admission": wire.NewID(), "entry": wire.NewID(), "kind": "model", "subject": large, "version": "1.0.0",
		"area": "default", "state": "suspended", "valid_until": "2030-01-31", "evidence": proof,
	})
	soon(t, "the suspension of a model", func() bool { return !stage.uses(large) })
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
