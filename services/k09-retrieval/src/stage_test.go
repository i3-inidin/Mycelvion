// The stage of the tests: the running unit with a real database and, where a test needs it, a real
// event transport with K12 as consumer. The trust kernel are stand-ins.

package main

import (
	"encoding/json/v2"
	"maps"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
)

const (
	administrator = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	employee      = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	area          = wire.Area("sales")
)

// publisher is the unit on the event transport.
var publisher = transport.Unit{Workload: "k09", Publishes: api.Events}

func TestMain(m *testing.M) { os.Exit(knowledgetest.Main(m)) }

// stage is the running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t *testing.T
	// settings are those of the unit.
	settings map[string]string
	unit     *trusttest.Unit
	// address is that of the unit, also when it is not ready.
	address string
	// events are those that K12 gets.
	events *knowledgetest.Listener
}

// start runs the unit. K12 follows the given subjects of its events.
func start(t *testing.T, subjects ...string) *stage {
	t.Helper()
	made := prepare(t, subjects...)
	made.run()
	return made
}

// prepare sets up everything around the unit. K03 lets the administrator manage the knowledge of every
// area.
func prepare(t *testing.T, subjects ...string) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, settings: map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == administrator && asked.Action == "knowledge.manage"
	})
	if len(subjects) > 0 {
		made.events = knowledgetest.Listen(t, made.Installation, publisher, subjects...)
		made.settings = made.events.Settings
	}
	maps.Copy(made.settings, storetest.Settings(t, made.Installation))
	made.settings["K10_ADDRESS"], made.settings["K17_ADDRESS"] = "https://127.0.0.1:1", "https://127.0.0.1:1"
	return made
}

// run starts the unit and waits until it is ready.
func (s *stage) run() {
	s.t.Helper()
	s.unit = s.Start(component(), s.settings)
	s.address = s.unit.Address()
}

// expect waits for the next event, which must be of a type, and reads its data.
func (s *stage) expect(kind string, data any) {
	s.t.Helper()
	s.events.Expect(s.t, kind, data)
}

// caller calls the unit as another component does.
type caller struct {
	stage *stage
	calls *client.Client
	// token is that of the person behind the calls, or nil.
	token *callctx.Token
}

// as returns the calls of a person in an area.
func (s *stage) as(person wire.Pseudonym, area wire.Area) *caller {
	s.t.Helper()
	return s.with(callctx.Token{Subject: person, Area: area, Scope: "read:knowledge"})
}

// with returns the calls of K01 with a token.
func (s *stage) with(token callctx.Token) *caller {
	s.t.Helper()
	return s.from("k01", &token)
}

// from returns the calls of a component, for the person of a token or on its own account.
func (s *stage) from(workload string, token *callctx.Token) *caller {
	s.t.Helper()
	provider := client.Provider{Workload: "k09", Address: s.address, Contract: api.Retrieval}
	if token == nil {
		return &caller{s, s.Client(workload, provider, nil), nil}
	}
	return &caller{s, s.Client(workload, provider, s.Issuer.Session(*token)), token}
}

// call calls an operation and returns the refusal, or nil.
func (c *caller) call(purpose, operation string, input client.Input, answer any) *problem.Problem {
	c.stage.t.Helper()
	_, refused := c.fetch(purpose, operation, input, answer)
	return refused
}

// fetch calls an operation and returns the whole answer, or the refusal.
func (c *caller) fetch(
	purpose, operation string, input client.Input, answer any,
) (*client.Output, *problem.Problem) {
	c.stage.t.Helper()
	call := callctx.NewCall(purpose)
	call.Token = c.token
	ctx, cancel := callctx.With(c.stage.t.Context(), call)
	defer cancel()
	output, err := c.calls.Call(ctx, operation, input, answer)
	if err == nil {
		return output, nil
	}
	received, answered := client.Received(err)
	if !answered {
		c.stage.t.Fatalf("%s: %v", operation, err)
	}
	return nil, received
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
