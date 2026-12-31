// Package registrytest has a stand-in for K04 that admits what a test says.
package registrytest

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/registry"
)

// Agent is the version of an agent that is in force in an area.
type Agent struct {
	Entry wire.ID
	Area  wire.Area
	// Manifest is what the version says, Limits are those of its admission.
	Manifest, Limits map[string]any
}

// Manifest returns the manifest of an agent for the people of an area.
func Manifest() map[string]any {
	return map[string]any{
		"description": "Answers questions about travel costs", "instructions": "Answer from the documents.",
		"models": []string{"small-2"}, "data_classes": []string{"internal"}, "autonomy": "supervised",
		"rule_of_two": []string{"sensitive_data"},
	}
}

// Registry is K04.
type Registry struct {
	// Address is where it listens.
	Address string

	catalogue *problem.Catalogue

	mu      sync.Mutex
	agents  []Agent
	swapped map[string]any
	failure string
	asked   int
}

// Start starts K04 without any agent.
func Start(t *testing.T, kernel *trusttest.Kernel) *Registry {
	t.Helper()
	made := &Registry{catalogue: servicetest.Catalogue(t, "k04")}
	made.Address = kernel.Serve("k04", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k04"),
		Provided: []server.Provided{{Contract: registry.Contract, Handlers: server.Handlers{
			"checkAdmission": made.checkAdmission, "getVersion": made.getVersion,
		}}},
	})
	return made
}

// Admit admits an agent, or changes its admission.
func (r *Registry) Admit(agent Agent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agents = append([]Agent{agent}, r.agents...)
}

// Swap lets K04 answer with another manifest than the one it has admitted.
func (r *Registry) Swap(manifest map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.swapped = manifest
}

// Fail lets every question fail with a reason such as halted.provider; an empty reason ends that.
func (r *Registry) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// Asked returns how many questions K04 has had.
func (r *Registry) Asked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// find returns the first agent that matches.
func (r *Registry) find(matches func(Agent) bool) (agent Agent, known bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked++
	if r.failure != "" {
		return Agent{}, false, r.catalogue.New(r.failure)
	}
	for _, each := range r.agents {
		if matches(each) {
			return each, true, nil
		}
	}
	return Agent{}, false, nil
}

// checkAdmission answers the operation of the same name.
func (r *Registry) checkAdmission(_ context.Context, request *server.Request) (*server.Answer, error) {
	query := request.Query
	found, known, err := r.find(func(each Agent) bool {
		return string(each.Entry) == query.Get("subject") && string(each.Area) == query.Get("area")
	})
	if err != nil {
		return nil, err
	}
	if !known || query.Get("kind") != "agent" || request.Call.Purpose != "system.admissions" {
		return server.JSON(http.StatusOK, map[string]any{"admitted": false, "state": "none", "max_age": 60}), nil
	}
	hash, err := hashOf(found.Manifest)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{
		"admitted": true, "state": "admitted", "entry": found.Entry, "admission": wire.NewID(),
		"version": "1.0.0", "manifest_hash": hash, "limits": found.Limits, "max_age": 60,
	}), nil
}

// getVersion answers the operation of the same name.
func (r *Registry) getVersion(_ context.Context, request *server.Request) (*server.Answer, error) {
	found, known, err := r.find(func(each Agent) bool { return string(each.Entry) == request.Path["entry"] })
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, r.catalogue.New("invalid.not_found")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	manifest := found.Manifest
	if r.swapped != nil {
		manifest = r.swapped
	}
	hash, err := hashOf(manifest)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, map[string]any{
		"entry": found.Entry, "version": request.Path["version"], "manifest": manifest, "manifest_hash": hash,
		"origin": "human", "created": wire.Now(), "created_by": "p-01h2xcejqtf2nbrexx3vqjhp49",
	}), nil
}

// hashOf returns the hash of a manifest as K04 builds it.
func hashOf(manifest map[string]any) (wire.Hash, error) {
	text, err := wire.Canonical(manifest)
	return wire.SHA256(text), err
}
