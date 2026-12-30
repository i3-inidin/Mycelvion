// The stage of the tests: the running unit with a real database and, where a test needs them, a real
// event transport and a consumer of its events. K02, K03, K08 and K13 are stand-ins; K03 decides by the
// rules that every installation starts with (contracts/k03-policies).

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/api"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

const patience = 20 * time.Second

// The people of the tests. The owner and the deputy answer for the entries. The area works has a registry
// administrator and somebody who only admits; the foreigner is the administrator of the area trade.
const (
	owner     wire.Pseudonym = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	deputy    wire.Pseudonym = "p-bbbbbbbbbbbbbbbbbbbbbbbbbb"
	admin     wire.Pseudonym = "p-cccccccccccccccccccccccccc"
	auditor   wire.Pseudonym = "p-dddddddddddddddddddddddddd"
	colleague wire.Pseudonym = "p-eeeeeeeeeeeeeeeeeeeeeeeeee"
	outsider  wire.Pseudonym = "p-ffffffffffffffffffffffffff"
	reviewer  wire.Pseudonym = "p-gggggggggggggggggggggggggg"
	foreigner wire.Pseudonym = "p-hhhhhhhhhhhhhhhhhhhhhhhhhh"
)

// areas says in which area somebody works.
var areas = map[wire.Pseudonym]wire.Area{
	owner: "works", deputy: "works", admin: "works", auditor: "works", colleague: "works", reviewer: "works",
	outsider: "trade", foreigner: "trade",
}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t       *testing.T
	unit    *trusttest.Unit
	address string
	builder *builder
	// given are the settings of the database and of K08, the same for every instance.
	given map[string]string

	mu      sync.Mutex
	clients map[string]*client.Client
}

// alone are the settings of a unit without an event transport. Its events wait, which must not disturb
// anything.
var alone = map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}

// start runs the unit without an event transport.
func start(t *testing.T, settings map[string]string) *stage {
	t.Helper()
	all := maps.Clone(alone)
	maps.Copy(all, settings)
	return begin(t, trusttest.New(t), all)
}

// startWithEvents runs the unit with an event transport and a consumer of its events.
func startWithEvents(t *testing.T) (*stage, *heard) {
	t.Helper()
	kernel, listener := trusttest.New(t), &heard{}
	carrier := eventstest.Start(t, kernel.Installation,
		transport.Unit{Workload: "k04", Publishes: api.Events}, transport.Unit{Workload: "k03", Follows: follows})
	made := begin(t, kernel, carrier.Settings())
	if _, err := unittest.Run(t, kernel.Installation, "k03", carrier.Settings(), listener.follow); err != nil {
		t.Fatal(err)
	}
	return made, listener
}

// begin runs the unit with a database and a K08 of its own.
func begin(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	kernel.Rules.Allow(decide)
	made := &stage{Kernel: kernel, t: t, given: storetest.Settings(t, kernel.Installation)}
	made.builder, made.given["K08_ADDRESS"] = newBuilder(t, kernel)
	made.run(settings)
	return made
}

// another runs a second instance of the unit with the same database, without an event transport.
func (s *stage) another() *stage {
	s.t.Helper()
	made := &stage{Kernel: s.Kernel, t: s.t, builder: s.builder, given: s.given}
	made.run(alone)
	return made
}

// run starts the unit and waits until it is ready.
func (s *stage) run(settings map[string]string) {
	s.t.Helper()
	all := maps.Clone(s.given)
	maps.Copy(all, settings)
	s.clients = map[string]*client.Client{}
	s.unit = s.Start(component(), all)
	s.address = s.unit.Address()
}

// decide says what K03 allows: owner and responsible person manage an entry, registry administrators
// all entries of their area, and auditors read. Registry administrators admit what is not their own and
// has no high risk.
func decide(asked trusttest.Asked) bool {
	about := func(name string) string { return fmt.Sprint(asked.Resource.Attributes[name]) }
	who := string(asked.Subject)
	if asked.Acting != "" || about("area") != string(areas[asked.Subject]) {
		return false
	}
	administers := asked.Subject == admin || asked.Subject == foreigner
	answers := about("owner") == who || about("responsible") == who || administers
	admits := administers || asked.Subject == reviewer
	switch registry.Action(asked.Action) {
	case registry.Read:
		return answers || admits || asked.Subject == auditor
	case registry.Manage:
		return answers
	case registry.Admit:
		return admits && about("owner") != who && about("risk_class") != string(registry.High)
	}
	return false
}

// request is a call of the unit: by a person through K01, or by a component on its own account.
type request struct {
	by        wire.Pseudonym
	component string
	operation string
	entry     wire.ID
	version   string
	admission wire.ID
	query     url.Values
	// key is the Idempotency-Key; every request that changes something has one of its own otherwise.
	key  string
	body any
}

// do sends a request, reads the answer into a value and returns the code of an error, without the
// component.
func (s *stage) do(wanted request, into any) string {
	s.t.Helper()
	call, caller := callctx.NewCall("operations"), "k01"
	if wanted.by != "" {
		call.Token = &callctx.Token{Subject: wanted.by, Area: areas[wanted.by]}
	} else {
		call.Purpose, caller = "system.admissions", wanted.component
	}
	ctx, cancel := callctx.With(s.t.Context(), call)
	defer cancel()
	path := map[string]string{
		"entry": string(wanted.entry), "version": wanted.version, "admission": string(wanted.admission),
	}
	input := client.Input{Path: path, Query: wanted.query, Body: wanted.body}
	if wanted.body != nil {
		key := wanted.key
		if key == "" {
			key = string(wire.NewID())
		}
		input.Header = http.Header{"Idempotency-Key": {key}}
	}
	_, err := s.client(caller, wanted.by).Call(ctx, wanted.operation, input, into)
	if err == nil {
		return ""
	}
	if received, answered := client.Received(err); answered {
		return strings.TrimPrefix(received.Code, "k04.")
	}
	return err.Error()
}

// client returns the client of a component, with the session of a person if there is one.
func (s *stage) client(caller string, by wire.Pseudonym) *client.Client {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	name := caller + " " + string(by)
	if s.clients[name] == nil {
		var session client.Tokens
		if by != "" {
			session = s.Issuer.Session(callctx.Token{Subject: by, Area: areas[by]})
		}
		s.clients[name] = s.Client(caller, client.Provider{
			Workload: "k04", Address: s.address, Contract: api.Registry,
		}, session)
	}
	return s.clients[name]
}

// must sends a request that has to succeed.
func (s *stage) must(wanted request, into any) {
	s.t.Helper()
	if code := s.do(wanted, into); code != "" {
		s.t.Fatalf("%s: %s", wanted.operation, code)
	}
}

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// entry returns a request for an entry of the owner; changes overwrite its members.
func entry(kind registry.Kind, changes map[string]any) map[string]any {
	made := map[string]any{
		"kind": kind, "name": "An entry of the tests", "area": "works", "owner": owner, "responsible": deputy,
		"purpose": "answer-question", "risk_class": "limited",
	}
	maps.Copy(made, changes)
	return made
}

// model returns a request for a model.
func model(subject string) map[string]any {
	return entry(registry.Model, map[string]any{"subject": subject})
}

// follows are the events of K04 that the consumer of the tests gets.
var follows = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k04.entries"},
	{Provider: api.Events, Subject: "mycelvion.k04.admissions"},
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

// data returns the data of the events of a type so far.
func (h *heard) data(t *testing.T, kind string) []map[string]any {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	var found []map[string]any
	for _, event := range h.events {
		if event.Type != kind {
			continue
		}
		var data map[string]any
		if err := event.Decode(&data); err != nil {
			t.Fatal(err)
		}
		found = append(found, data)
	}
	return found
}
