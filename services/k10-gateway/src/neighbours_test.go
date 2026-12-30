// The neighbours of the gateway in its tests: K02 for the groups of people, and K04 for what is
// admitted.

package main

import (
	"context"
	"net/http"
	"sync"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
)

// neighbour is a component that a test lets fail.
type neighbour struct {
	catalogue *problem.Catalogue

	mu      sync.Mutex
	failure string
	asked   int
}

// take counts a question and returns the failure that the test wants. The caller holds the lock.
func (n *neighbour) take() error {
	n.asked++
	if n.failure != "" {
		return n.catalogue.New(n.failure)
	}
	return nil
}

// fail lets every question fail with a reason; an empty one ends that.
func (n *neighbour) fail(reason string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.failure = reason
}

// questions returns how often the component was asked.
func (n *neighbour) questions() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.asked
}

// provide starts the stand-in of a component and returns its address.
func (s *stage) provide(component string, provided *contract.Contract, handlers server.Handlers) string {
	catalogue := api.Catalogue
	if component != "k10-adapter" {
		catalogue = servicetest.Catalogue(s.t, component)
	}
	return s.Serve(component, server.Settings{
		Catalogue: catalogue, Verifier: s.Issuer.Verifier(component),
		Provided: []server.Provided{{Contract: provided, Handlers: handlers}},
	})
}

// directory is what K02 knows about people.
type directory struct {
	neighbour
	groups map[string][]string
}

// getFacts answers the operation of the same name.
func (d *directory) getFacts(_ context.Context, request *server.Request) (*server.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.take(); err != nil {
		return nil, err
	}
	person := request.Path["principal"]
	groups, known := d.groups[person]
	if !known {
		return nil, d.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{
		"principal": person, "kind": "person", "state": "active", "areas": []wire.Area{area}, "groups": groups,
		"as_of": wire.Now(),
	}).WithHeader("Cache-Control", "max-age=10"), nil
}

// admissions is what K04 has admitted: the data classes by model, all in the area of the tests.
type admissions struct {
	neighbour
	models map[string][]string
}

// admit admits a model for some data classes; without any its admission ends.
func (a *admissions) admit(model string, classes ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.models, model)
	if len(classes) > 0 {
		a.models[model] = classes
	}
}

// check answers the operation checkAdmission.
func (a *admissions) check(_ context.Context, request *server.Request) (*server.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.take(); err != nil {
		return nil, err
	}
	classes, admitted := a.models[request.Query.Get("subject")]
	ours := request.Query.Get("area") == string(area) && request.Query.Get("kind") == "model"
	if !admitted || !ours || request.Call.Purpose != "system.admissions" {
		return server.JSON(http.StatusOK, map[string]any{"admitted": false, "state": "none", "max_age": 60}), nil
	}
	return server.JSON(http.StatusOK, map[string]any{
		"admitted": true, "state": "admitted", "limits": map[string]any{"data_classes": classes}, "max_age": 60,
	}), nil
}

// revoked lets K04 tell that the admission of a model has ended.
func (s *stage) revoked(model string) {
	s.t.Helper()
	announce := func(ctx context.Context, base *unit.Base) error {
		bus, err := events.Connect(base, registry.Events)
		if err != nil {
			return err
		}
		event, err := bus.New(wire.NewID(), "k04.admission.changed", map[string]any{
			"admission": wire.NewID(), "entry": wire.NewID(), "kind": "model", "subject": model,
			"version": "1.0.0", "area": area, "state": "revoked", "valid_until": "2030-01-01",
			"evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)},
		})
		if err != nil {
			return err
		}
		return base.Await(ctx, "k18-nats", func(ctx context.Context) error { return bus.Publish(ctx, event) })
	}
	if _, err := unittest.Run(s.t, s.Installation, "k04", s.carrier.Settings(), announce); err != nil {
		s.t.Fatal(err)
	}
}
