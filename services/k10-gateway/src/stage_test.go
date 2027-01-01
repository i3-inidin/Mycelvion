// The stage of the tests: the running gateway with a real database, a real event transport and K15 as
// a consumer of its events. The trust kernel and the neighbours are stand-ins.

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/carrier"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/presidio"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
)

const (
	administrator = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	employee      = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	area          = wire.Area("works")

	patience = 20 * time.Second
)

// follows are the events of K10 that K15 gets.
var follows = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k10.providers"},
	{Provider: api.Events, Subject: "mycelvion.k10.models"},
	{Provider: api.Events, Subject: "mycelvion.k10.rules"},
}

// watches are the events that K10 itself looks at.
var watches = []transport.Follow{
	{Provider: registry.Events, Subject: "mycelvion.k04.admissions"},
	{Provider: registry.Events, Subject: "mycelvion.k04.entries"},
}

// ownNumbers is the configuration of an operator whose areas have numbers of their own.
const ownNumbers = `{"masking":{"patterns":[
	{"name":"customer number","area":"works","pattern":"\\bC-[0-9]{6}\\b"},
	{"name":"case number","area":"trade","pattern":"\\bR-[0-9]{4}\\b"}]}}`

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running gateway with everything around it.
type stage struct {
	*trusttest.Kernel

	t         *testing.T
	unit      *trusttest.Unit
	carrier   *eventstest.Transport
	directory *directory
	registry  *admissions
	outlet    *outlet
	purse     *purse
	analyst   *analyst
	settings  map[string]string

	mu    sync.Mutex
	heard []events.Event
}

// start runs the unit, its neighbours and a consumer of its events. K03 lets the administrator manage
// the installation and one area.
func start(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, analyst: &analyst{}}
	made.directory = &directory{
		neighbour: neighbour{catalogue: servicetest.Catalogue(t, "k02")},
		groups:    map[string][]string{string(employee): {"g-field"}},
	}
	made.registry = &admissions{
		neighbour: neighbour{catalogue: servicetest.Catalogue(t, "k04")}, models: map[string][]string{},
	}
	made.outlet = &outlet{neighbour: neighbour{catalogue: api.Catalogue}}
	made.purse = &purse{
		neighbour: neighbour{catalogue: servicetest.Catalogue(t, "k16")}, most: 1_000, bookings: map[string]*booking{},
	}
	made.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Subject == administrator && asked.Action == "model.manage" &&
			slices.Contains([]string{"installation", "area/" + string(area)}, asked.Resource.ID)
	})
	made.carrier = eventstest.Start(t, made.Installation,
		transport.Unit{Workload: "k10", Publishes: api.Events, Watches: watches},
		transport.Unit{Workload: "k04", Publishes: registry.Events}, transport.Unit{Workload: "k15", Follows: follows})
	settings := storetest.Settings(t, made.Installation)
	maps.Copy(settings, made.carrier.Settings())
	settings["FACTS_ADDRESS"] = made.provide("k02", tokens.Contract, server.Handlers{
		"getFacts": made.directory.getFacts,
	})
	settings["K04_ADDRESS"] = made.provide("k04", registry.Contract, server.Handlers{
		"checkAdmission": made.registry.check,
	})
	settings["K10_ADAPTER_ADDRESS"] = made.provide("k10-adapter", carrier.Contract, server.Handlers{
		"generateAt": made.outlet.generateAt, "embedAt": made.outlet.embedAt, "rerankAt": made.outlet.rerankAt,
	})
	settings["K16_ADDRESS"] = made.provide("k16", budget.Contract, server.Handlers{
		"reserve": made.purse.reserve, "commit": made.purse.commit, "release": made.purse.release,
	})
	settings["K10_MASKING_ADDRESS"] = made.Program(presidio.Name, made.analyst.start(t), "k10")
	settings["CONFIGURATION_FILE"] = configured(t, ownNumbers)
	made.settings = settings
	made.unit = made.Start(component(), settings)
	made.unit.Address()
	if _, err := unittest.Run(t, made.Installation, "k15", made.carrier.Settings(), made.follow); err != nil {
		t.Fatal(err)
	}
	return made
}

// follow connects the consumer.
func (s *stage) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	for _, one := range follows {
		if err := bus.Follow(one.Provider, one.Subject, func(_ context.Context, event events.Event) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.heard = append(s.heard, event)
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// expect waits until exactly the events of the given types have come. Two subjects have no common
// order.
func (s *stage) expect(kinds ...string) {
	s.t.Helper()
	slices.Sort(kinds)
	for end := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
		s.mu.Lock()
		got := make([]string, len(s.heard))
		for index, event := range s.heard {
			got[index] = event.Type
		}
		s.mu.Unlock()
		if slices.Sort(got); slices.Equal(got, kinds) {
			return
		}
		if time.Now().After(end) {
			s.t.Fatalf("events %v, expected %v\n%s", got, kinds, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// caller is a component that calls the gateway, for a person or on its own account.
type caller struct {
	stage *stage
	calls *client.Client
	token *callctx.Token
}

// as returns a component; without a person it calls on its own account.
func (s *stage) as(workload string, person wire.Pseudonym) *caller {
	s.t.Helper()
	if person == "" {
		return &caller{s, s.Client(workload, s.provider(), nil), nil}
	}
	return s.with(workload, callctx.Token{Subject: person, Area: area})
}

// with returns a component that calls with a token.
func (s *stage) with(workload string, token callctx.Token) *caller {
	s.t.Helper()
	return &caller{s, s.Client(workload, s.provider(), s.Issuer.Session(token)), &token}
}

// purpose returns what the caller calls for. No agent may act under that of the others.
func (c *caller) purpose() string {
	if c.token != nil {
		if _, acts := c.token.Agent(); acts {
			return "act-on-behalf"
		}
	}
	return "operations"
}

// provider describes the gateway for those who call it.
func (s *stage) provider() client.Provider {
	return client.Provider{Workload: "k10", Address: s.unit.Address(), Contract: api.Model}
}

// call calls an operation and returns the code of a refusal.
func (c *caller) call(operation string, input client.Input, answer any) (*client.Output, string) {
	c.stage.t.Helper()
	call := callctx.NewCall(c.purpose())
	call.Token = c.token
	ctx, cancel := callctx.With(c.stage.t.Context(), call)
	defer cancel()
	output, err := c.calls.Call(ctx, operation, input, answer)
	if err == nil {
		return output, ""
	}
	if received, answered := client.Received(err); answered {
		return nil, received.Code
	}
	c.stage.t.Fatalf("%s: %v", operation, err)
	return nil, ""
}

// errHeard ends a stream of which the test has heard enough.
var errHeard = errors.New("enough heard")

// watch reads a stream until heard returns false, the context ends or the stream says why it cannot go
// on. It returns the code of that error.
func (c *caller) watch(
	ctx context.Context, operation string, body any, heard func(name string, data []byte) bool,
) string {
	c.stage.t.Helper()
	call := callctx.NewCall(c.purpose())
	call.Token = c.token
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	err := c.calls.Watch(ctx, operation, client.Input{Body: body}, patience, func(name string, data []byte) error {
		if heard(name, data) {
			return nil
		}
		return errHeard
	})
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	if !errors.Is(err, errHeard) && ctx.Err() == nil {
		c.stage.t.Errorf("the stream ends with %v", err)
	}
	return ""
}

// based returns the headers of a change that is based on a revision; 0 is an area without rules.
func based(revision int) http.Header {
	header := fresh()
	header.Set("If-Match", fmt.Sprintf("%q", fmt.Sprint(revision)))
	return header
}

// fresh returns the headers of a new request.
func fresh() http.Header { return http.Header{"Idempotency-Key": {string(wire.NewID())}} }

// decode reads JSON that a stand-in or a consumer got.
func decode[T any](t *testing.T, text []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(text, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// fieldsOf returns the fields of all entries of a type in the evidence chain.
func fieldsOf[T any](s *stage, kind string) []T {
	s.t.Helper()
	written := s.Chain.Entries(kind)
	found := make([]T, len(written))
	for index, entry := range written {
		found[index] = decode[T](s.t, entry.Fields)
	}
	return found
}
