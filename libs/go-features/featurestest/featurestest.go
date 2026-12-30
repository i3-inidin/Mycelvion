// Package featurestest plays the feature switches of K18 for the tests of a component. It serves the
// real contract over real connections; what is on is up to the test. Nothing here runs outside of tests.
package featurestest

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	component, workload = "k18", "k18-features"
	// maxAge is the number of seconds for which an answer counts.
	maxAge   = 60
	patience = 20 * time.Second
)

// Publisher is the unit whose rights the stand-in needs to announce changes.
var Publisher = transport.Unit{Workload: workload, Publishes: features.Events}

// place is a feature in an area.
type place struct {
	feature string
	area    wire.Area
}

// Switches stands in for K18. Every feature is off until the test switches it on.
type Switches struct {
	// Address is where components ask for the state.
	Address string

	t            *testing.T
	installation *servicetest.Installation
	enforced     map[string][]string
	bus          *events.Bus

	mu      sync.Mutex
	version int64
	states  map[place]string
	failure string
}

// New starts the stand-in. It ends with the test.
func New(t *testing.T, installation *servicetest.Installation) *Switches {
	t.Helper()
	enforced, err := features.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	made := &Switches{t: t, installation: installation, enforced: enforced, states: map[place]string{}}
	made.Address = installation.Serve(workload, server.Settings{
		Catalogue: servicetest.Catalogue(t, component),
		Provided: []server.Provided{{
			Contract: features.Contract, Handlers: server.Handlers{"getFeatureState": made.state},
		}},
		Verifier: &callctx.Verifier{Keys: noKeys},
	})
	return made
}

// noKeys lets the stand-in refuse every token: nobody administers features here.
func noKeys(context.Context) (jose.KeySet, error) {
	return jose.KeySet{}, nil
}

// Settings returns the setting with which a unit finds the stand-in.
func (s *Switches) Settings() map[string]string {
	return map[string]string{"K18_FEATURES_ADDRESS": s.Address}
}

// Announce tells every later change over an event transport, as K18 does. The transport must know the
// unit Publisher. Without it a component learns of a change when it asks again.
func (s *Switches) Announce(carrier *eventstest.Transport) {
	s.t.Helper()
	connect := func(_ context.Context, base *unit.Base) (err error) {
		s.bus, err = events.Connect(base, features.Events)
		return err
	}
	if _, err := unittest.Run(s.t, s.installation, workload, carrier.Settings(), connect); err != nil {
		s.t.Fatal(err)
	}
	for end := time.Now().Add(patience); s.bus.Fault() != nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("the stand-in cannot announce changes: %v", s.bus.Fault())
		}
	}
}

// On switches a feature on in some areas.
func (s *Switches) On(feature string, areas ...wire.Area) {
	s.t.Helper()
	s.change(feature, "activated", "on", areas)
}

// Off switches a feature off in some areas.
func (s *Switches) Off(feature string, areas ...wire.Area) {
	s.t.Helper()
	s.change(feature, "deactivated", "off", areas)
}

// Fail lets every question fail with a reason such as halted.provider; an empty reason ends that.
func (s *Switches) Fail(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failure = reason
}

// change stores a change and then tells it, in the order of K18.
func (s *Switches) change(feature, kind, state string, areas []wire.Area) {
	s.t.Helper()
	if _, shipped := s.enforced[feature]; !shipped {
		s.t.Fatalf("the catalogue has no feature %q", feature)
	}
	s.mu.Lock()
	s.version++
	version := s.version
	for _, area := range areas {
		s.states[place{feature, area}] = state
	}
	s.mu.Unlock()
	if s.bus == nil {
		return
	}
	event, err := s.bus.New(wire.NewID(), "k18.feature", map[string]any{
		"feature": feature, "areas": areas, "change": kind, "state_version": version,
	})
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.bus.Publish(s.t.Context(), event); err != nil {
		s.t.Fatal(err)
	}
}

// state answers a component with the features that it enforces, and with no others.
func (s *Switches) state(_ context.Context, request *server.Request) (*server.Answer, error) {
	failures := servicetest.Catalogue(s.t, component)
	caller, _, _ := strings.Cut(request.Call.Caller, "-")
	if request.Query.Get("component") != caller {
		return nil, failures.New("forbidden.denied")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != "" {
		return nil, failures.New(s.failure)
	}
	states := []map[string]any{}
	for each, state := range s.states {
		if slices.Contains(s.enforced[each.feature], caller) {
			states = append(states, map[string]any{"feature": each.feature, "area": each.area, "state": state})
		}
	}
	return server.JSON(http.StatusOK, map[string]any{
		"catalogue_version": "test", "state_version": s.version, "max_age_seconds": maxAge, "states": states,
	}), nil
}
