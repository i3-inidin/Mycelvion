// The stage of the tests: the running unit with a real database, a real event transport and K20 as a
// consumer of its events. The trust kernel are stand-ins.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/url"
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
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	booking = "front.consumer-booking"

	patience = 20 * time.Second
)

// operations is the subject of the events of K18 that K20 follows.
var operations = transport.Follow{Provider: api.Events, Subject: "mycelvion.k18.operations"}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// told is what an event says.
type told struct {
	Feature string        `json:"feature"`
	Areas   []wire.Area   `json:"areas"`
	Kind    switches.Kind `json:"change"`
	Version int64         `json:"state_version"`
}

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	settings map[string]string

	mu    sync.Mutex
	heard []told
}

// start runs the unit of a release and a consumer of its events. It compares itself with the evidence
// chain every second.
func start(t *testing.T, catalogue *switches.Catalogue) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t}
	carrier := eventstest.Start(t, made.Installation,
		transport.Unit{Workload: "k18-features", Publishes: api.Events},
		transport.Unit{Workload: "k20", Follows: []transport.Follow{operations}})
	made.settings = storetest.Settings(t, made.Installation)
	maps.Copy(made.settings, carrier.Settings())
	made.settings["COMPARISON_INTERVAL"] = "1s"
	if _, err := unittest.Run(t, made.Installation, "k20", carrier.Settings(), made.follow); err != nil {
		t.Fatal(err)
	}
	made.run(catalogue)
	return made
}

// run starts the unit of a release over the same database, instead of the one before.
func (s *stage) run(catalogue *switches.Catalogue) {
	s.t.Helper()
	if s.unit != nil {
		if err := s.unit.Stop(); err != nil {
			s.t.Fatal(err)
		}
	}
	s.unit = s.Start(component(func() (*switches.Catalogue, error) { return catalogue, nil }), s.settings)
	s.unit.Address()
}

// follow connects the consumer.
func (s *stage) follow(_ context.Context, base *unit.Base) error {
	bus, err := events.Connect(base, nil)
	if err != nil {
		return err
	}
	return bus.Follow(operations.Provider, operations.Subject, func(_ context.Context, event events.Event) error {
		var data told
		if err := event.Decode(&data); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.heard = append(s.heard, data)
		return nil
	})
}

// hear waits until the consumer has heard of a change and returns what it was told.
func (s *stage) hear(number int64) told {
	s.t.Helper()
	var found told
	s.eventually("an event of the change", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		index := slices.IndexFunc(s.heard, func(one told) bool { return one.Version == number })
		if index >= 0 {
			found = s.heard[index]
		}
		return index >= 0
	})
	return found
}

// eventually waits until something is the case.
func (s *stage) eventually(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("not there: %s\n%s", what, strings.Join(s.unit.Log.Messages(), "\n"))
		}
	}
}

// write puts an entry into the evidence chain that the unit knows nothing about, as if its confirmation
// had got lost.
func (s *stage) write(entry switches.Entry) {
	s.t.Helper()
	calls := s.Client("k18-features", evidence.Provider(s.Chain.Address), nil)
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("operations"))
	defer end()
	_, err := evidence.NewWriter("k18-features", calls, api.Catalogue).
		Write(ctx, evidence.Entry{Type: "k18.feature", Fields: entry})
	if err != nil {
		s.t.Fatal(err)
	}
}

// proven returns the entries about switches.
func (s *stage) proven() []switches.Entry {
	s.t.Helper()
	var found []switches.Entry
	for _, entry := range s.Chain.Entries("k18.feature") {
		var fields switches.Entry
		if err := json.Unmarshal(entry.Fields, &fields); err != nil {
			s.t.Fatal(err)
		}
		found = append(found, fields)
	}
	return found
}

// state is what a component gets.
type state struct {
	Catalogue string            `json:"catalogue_version"`
	Version   int64             `json:"state_version"`
	MaxAge    int               `json:"max_age_seconds"`
	States    []switches.Switch `json:"states"`
}

// read asks for the state as a workload and returns the code of a refusal.
func (s *stage) read(workload, component string) (state, string) {
	s.t.Helper()
	address := "https://" + s.unit.Log.Attribute(s.t, "ready", "address")
	calls := s.Client(workload, client.Provider{
		Workload: "k18-features", Address: address, Contract: api.Features,
	}, nil)
	ctx, end := callctx.With(s.t.Context(), callctx.NewCall("system.feature-state"))
	defer end()
	var answer state
	_, err := calls.Call(ctx, "getFeatureState", client.Input{Query: url.Values{"component": {component}}}, &answer)
	if err == nil {
		return answer, ""
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatal(err)
	}
	return answer, received.Code
}

// shipped returns the catalogue of this release.
func shipped(t *testing.T) *switches.Catalogue {
	t.Helper()
	catalogue, err := switches.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	return catalogue
}

// settingsOf returns the settings of a unit without an event transport, which must not stop it.
func settingsOf(t *testing.T, installation *servicetest.Installation) map[string]string {
	t.Helper()
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	maps.Copy(settings, storetest.Settings(t, installation))
	return settings
}
