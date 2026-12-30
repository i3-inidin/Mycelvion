// The stage of the tests: the running unit with a real database and, where a test needs it, a real
// event transport with K12 as consumer. The trust kernel are stand-ins.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
)

const (
	administrator = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	employee      = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	area          = wire.Area("sales")

	patience = 20 * time.Second
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t    *testing.T
	unit *trusttest.Unit
	// heard are the events that K12 gets.
	heard chan events.Event
}

// start runs the unit. K12 follows the given subjects of its events. K03 lets the administrator manage
// the knowledge of every area.
func start(t *testing.T, subjects ...string) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: make(chan events.Event, 100)}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == administrator && asked.Action == "knowledge.manage"
	})
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	if len(subjects) > 0 {
		settings = made.listen(subjects)
	}
	maps.Copy(settings, storetest.Settings(t, made.Installation))
	made.unit = made.Start(component(), settings)
	made.unit.Address()
	return made
}

// listen runs the event transport and K12 as a consumer, and returns the settings to reach it.
func (s *stage) listen(subjects []string) map[string]string {
	s.t.Helper()
	follows := make([]transport.Follow, len(subjects))
	for index, subject := range subjects {
		follows[index] = transport.Follow{Provider: api.Events, Subject: subject}
	}
	carrier := eventstest.Start(s.t, s.Installation,
		transport.Unit{Workload: "k09", Publishes: api.Events}, transport.Unit{Workload: "k12", Follows: follows})
	hear := func(_ context.Context, event events.Event) error {
		s.heard <- event
		return nil
	}
	connect := func(_ context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, nil)
		for _, follow := range follows {
			if err == nil {
				err = bus.Follow(follow.Provider, follow.Subject, hear)
			}
		}
		return err
	}
	if _, err := unittest.Run(s.t, s.Installation, "k12", carrier.Settings(), connect); err != nil {
		s.t.Fatal(err)
	}
	return carrier.Settings()
}

// expect waits for the next event, which must be of a type, and reads its data.
func (s *stage) expect(kind string, data any) {
	s.t.Helper()
	select {
	case event := <-s.heard:
		if event.Type != kind {
			s.t.Fatalf("event %s, expected %s", event.Type, kind)
		}
		if err := json.Unmarshal(event.Data, data); err != nil {
			s.t.Fatal(err)
		}
	case <-time.After(patience):
		s.t.Fatalf("no event %s\n%s", kind, strings.Join(s.unit.Log.Messages(), "\n"))
	}
}

// await waits until something is there again.
func (s *stage) await(name string, there func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !there(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("%s does not come back\n%s", name, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// caller calls the unit as K01 does for a person.
type caller struct {
	stage *stage
	calls *client.Client
	token callctx.Token
}

// as returns the calls of a person in an area.
func (s *stage) as(person wire.Pseudonym, area wire.Area) *caller {
	s.t.Helper()
	token := callctx.Token{Subject: person, Area: area, Scope: "read:knowledge"}
	provider := client.Provider{Workload: "k09", Address: s.unit.Address(), Contract: api.Retrieval}
	return &caller{s, s.Client("k01", provider, s.Issuer.Session(token)), token}
}

// call calls an operation and returns the refusal, or nil.
func (c *caller) call(purpose, operation string, input client.Input, answer any) *problem.Problem {
	c.stage.t.Helper()
	call := callctx.NewCall(purpose)
	call.Token = &c.token
	ctx, cancel := callctx.With(c.stage.t.Context(), call)
	defer cancel()
	_, err := c.calls.Call(ctx, operation, input, answer)
	if err == nil {
		return nil
	}
	received, answered := client.Received(err)
	if !answered {
		c.stage.t.Fatalf("%s: %v", operation, err)
	}
	return received
}

// must calls an operation that has to succeed.
func (c *caller) must(purpose, operation string, input client.Input, answer any) {
	c.stage.t.Helper()
	if refused := c.call(purpose, operation, input, answer); refused != nil {
		c.stage.t.Fatalf("%s: %s, %s", operation, refused.Code, refused.Detail)
	}
}

// decode reads JSON that a stand-in got.
func decode[T any](t *testing.T, text []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(text, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
