// The stage of the tests: the running unit with a real database, a real event transport and a consumer
// of its events; K03, K04, K13, K17 and K18 are stand-ins.

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy/privacytest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry/registrytest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	issuer        = "https://idm.example.org"
	configuration = `{"areas": ["trade", "works"], "connections": [{"id": "staff", "issuer": "` + issuer + `",
  "areas": [{"group": "g-works", "area": "works"}, {"group": "g-trade", "area": "trade"}],
  "roles": [{"group": "g-admins", "role": "policy-admins", "area": "works"},
    {"group": "g-audit", "role": "auditors", "area": "trade"},
    {"group": "g-audit", "role": "auditors", "area": "works"}]}],
  "services": [{"name": "k09-sharepoint", "scopes": ["write:knowledge", "read:knowledge"]}],
  "audiences": [{"name": "k01", "for": ["k02", "k09"]}, {"name": "k02", "for": ["k03"]},
    {"name": "k05", "for": ["k02", "k09", "k10"]}, {"name": "k09-sharepoint", "for": ["k10"]}]}`
	patience = 20 * time.Second
)

// follows are the events of K02 that the consumer of the tests gets. In an installation several components
// share them.
var follows = []transport.Follow{
	{Provider: api.Events, Subject: "mycelvion.k02.persons"},
	{Provider: api.Events, Subject: "mycelvion.k02.agents"},
	{Provider: api.Events, Subject: "mycelvion.k02.delegations"},
	{Provider: api.Events, Subject: "mycelvion.k02.revocations"},
	{Provider: api.Events, Subject: "mycelvion.k02.findings"},
}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel
	*parts

	t        *testing.T
	unit     *trusttest.Unit
	database map[string]string
	// settings are those of every unit of K02.
	settings map[string]string
	heard    *heard
	k04      *registrytest.Registry
	k17      *privacytest.K17
}

// start runs the unit and a consumer of its events.
func start(t *testing.T) *stage {
	t.Helper()
	return startWith(t, configuration)
}

// startWith does the same with another configuration of the installation.
func startWith(t *testing.T, configuration string) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, heard: &heard{}}
	carrier := eventstest.Start(t, made.Installation, privacytest.Publisher,
		transport.Unit{Workload: "k02", Publishes: api.Events, Follows: []transport.Follow{
			{Provider: privacy.Events, Subject: privacy.Subject},
		}},
		transport.Unit{Workload: "k02-directory", Publishes: api.Events},
		transport.Unit{Workload: "k02-reconciler", Publishes: api.Events},
		transport.Unit{Workload: "k03", Follows: follows})
	file := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(file, []byte(configuration), 0o600); err != nil {
		t.Fatal(err)
	}
	made.database = storetest.Settings(t, made.Installation)
	made.k04 = registrytest.Start(t, made.Kernel)
	made.settings = map[string]string{"CONFIGURATION_FILE": file, "K04_ADDRESS": made.k04.Address}
	made.k17 = privacytest.Start(t, made.Installation, carrier, "k02")
	maps.Copy(made.settings, made.k17.Settings())
	maps.Copy(made.settings, carrier.Settings())
	maps.Copy(made.settings, made.database)
	made.unit = made.Start(describe("k02", func(base *unit.Base, connected *parts) (unit.Handler, error) {
		made.parts = connected
		return serve(base, connected)
	}), made.settings)
	made.unit.Address()
	if _, err := unittest.Run(t, made.Installation, "k03", carrier.Settings(), made.heard.follow); err != nil {
		t.Fatal(err)
	}
	return made
}

// another runs one more unit of K02 until the test ends.
func (s *stage) another(name string) *trusttest.Unit {
	s.t.Helper()
	own, err := component(name)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.Start(own, s.settings)
}

// stranger returns a way to a unit for somebody who has no certificate.
func (s *stage) stranger(workload string) *http.Transport {
	s.t.Helper()
	way := s.Identity("k12").Transport(workload)
	way.TLSClientConfig.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return &tls.Certificate{}, nil
	}
	s.t.Cleanup(way.CloseIdleConnections)
	return way
}

// wait returns as soon as a condition holds.
func (s *stage) wait(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Errorf("not seen in time: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
			s.t.Fatalf("the unit says %+v", s.unit.Report())
		}
	}
}

// expect waits until exactly the events of the given types have come.
func (s *stage) expect(kinds ...string) {
	s.t.Helper()
	slices.Sort(kinds)
	s.wait(fmt.Sprintf("the events %v", kinds), func() bool { return slices.Equal(s.heard.kinds(), kinds) })
}

// observe tells the directory about a person.
func (s *stage) observe(seen directory.Observation) directory.Person {
	s.t.Helper()
	person, err := s.directory.Observe(servicetest.Run(s.t), seen)
	if err != nil {
		s.t.Fatal(err)
	}
	return *person
}

// call lets a component call an operation of K02; raw content is a form. It returns the error of OAuth or
// the code of the problem.
func (s *stage) call(ctx context.Context, component, operation string, input client.Input, answer any) string {
	s.t.Helper()
	if input.Raw != nil {
		input.MediaType = "application/x-www-form-urlencoded"
	}
	_, err := s.Client(component, tokens.Provider(s.unit.Address()), nil).Call(ctx, operation, input, answer)
	var declared *client.Declared
	if errors.As(err, &declared) {
		return tokens.Refusal(err)
	}
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// ada returns what SCIM says about one person.
func ada(active bool, groups ...string) directory.Observation {
	return directory.Observation{
		Subject: directory.Subject{Issuer: issuer, ID: "7f1c"}, Source: directory.SCIM, Active: active,
		Names: directory.Names{Display: "Ada Example", User: "ada", Email: "ada@example.org"}, Groups: groups,
	}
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

// kinds returns the types of the events in alphabetical order; two subjects have no common order.
func (h *heard) kinds() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	kinds := make([]string, len(h.events))
	for index, event := range h.events {
		kinds[index] = event.Type
	}
	slices.Sort(kinds)
	return kinds
}

// data returns the data of the first event of a type.
func (h *heard) data(t *testing.T, kind string) map[string]any {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	index := slices.IndexFunc(h.events, func(event events.Event) bool { return event.Type == kind })
	if index < 0 {
		t.Fatalf("no event %s", kind)
	}
	var data map[string]any
	if err := h.events[index].Decode(&data); err != nil {
		t.Fatal(err)
	}
	return data
}
