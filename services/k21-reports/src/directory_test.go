// What K02 says of agents and K04 of tools in the tests.

package main

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/directory"
)

// registered is the entry of the agent in the registry.
const registered = "0190b7a1-5c1e-7c3a-9d56-3f0a3a5b1c02"

// register plays K02 and K04. The owner and the deputy answer for the one agent and for every tool; the
// tool mail also has an entry in the area of the outsider.
type register struct {
	identity, registry *problem.Catalogue

	mu     sync.Mutex
	silent bool
	// responsible is the responsible person of the agent.
	responsible wire.Pseudonym
	// standing and origin are what K04 says about the admission of the agent.
	standing, origin string
}

// startRegister starts both and returns the settings with their addresses.
func startRegister(t *testing.T, kernel *trusttest.Kernel) (*register, map[string]string) {
	t.Helper()
	made := &register{
		identity: servicetest.Catalogue(t, "k02"), registry: servicetest.Catalogue(t, "k04"), responsible: deputy,
		standing: "admitted", origin: "human",
	}
	return made, map[string]string{
		"FACTS_ADDRESS": kernel.Serve("k02", server.Settings{
			Catalogue: made.identity, Verifier: kernel.Issuer.Verifier("k02"),
			Provided: []server.Provided{{
				Contract: tokens.Contract, Handlers: server.Handlers{"getAgent": made.getAgent},
			}},
		}),
		"K04_ADDRESS": kernel.Serve("k04", server.Settings{
			Catalogue: made.registry, Verifier: kernel.Issuer.Verifier("k04"),
			Provided: []server.Provided{{
				Contract: directory.Registry, Handlers: server.Handlers{
					"listEntries": made.listEntries, "getEntry": made.getEntry,
					"checkAdmission": made.checkAdmission,
				},
			}},
		}),
	}
}

// silence lets both answer that they cannot say anything now, or ends that.
func (r *register) silence(silent bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.silent = silent
}

// handOver gives the agent another responsible person.
func (r *register) handOver(to wire.Pseudonym) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.responsible = to
}

// admit lets K04 say something else about the admission of the agent.
func (r *register) admit(state, origin string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.standing, r.origin = state, origin
}

// away returns the error of a silent component, or nil.
func (r *register) away(catalogue *problem.Catalogue) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.silent {
		return catalogue.New("halted.provider")
	}
	return nil
}

// getAgent answers the operation of the same name.
func (r *register) getAgent(_ context.Context, request *server.Request) (*server.Answer, error) {
	if err := r.away(r.identity); err != nil {
		return nil, err
	}
	if request.Path["agent"] != agent {
		return nil, r.identity.New("invalid.not_found")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return server.JSON(http.StatusOK, map[string]any{
		"name": "assistant", "pseudonym": agent, "state": "active", "owner": owner,
		"responsible": r.responsible, "area": "works", "autonomy_ceiling": "supervised", "max_runtime": "PT1H",
		"allowed_scopes": []string{"read:calendar/self"}, "admission_ref": registered,
		"qualification_review_due": "2027-06-01T00:00:00Z", "revision": 1,
		"evidence": wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256([]byte(agent))},
	}), nil
}

// listEntries answers the operation of the same name.
func (r *register) listEntries(_ context.Context, request *server.Request) (*server.Answer, error) {
	if err := r.away(r.registry); err != nil {
		return nil, err
	}
	name := request.Query.Get("subject")
	found := []map[string]any{
		entry(name, "active", owner, deputy), entry(name, "retired", colleague, colleague),
	}
	if name == "mail" {
		found = append(found, entry(name, "active", outsider, outsider))
	}
	return server.JSON(http.StatusOK, found), nil
}

// getEntry answers the operation of the same name.
func (r *register) getEntry(_ context.Context, request *server.Request) (*server.Answer, error) {
	if err := r.away(r.registry); err != nil {
		return nil, err
	}
	found := entry("crm", "active", owner, deputy)
	found["id"] = request.Path["entry"]
	return server.JSON(http.StatusOK, found), nil
}

// checkAdmission answers the operation of the same name.
func (r *register) checkAdmission(_ context.Context, request *server.Request) (*server.Answer, error) {
	if err := r.away(r.registry); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.standing
	if query := request.Query; query.Get("subject") != registered || query.Get("area") != "works" {
		state = "none"
	}
	return server.JSON(http.StatusOK, map[string]any{
		"admitted": state == "admitted", "state": state, "origin": r.origin, "max_age": 60,
	}), nil
}

// entry returns an entry of a tool in the area of its owner.
func entry(name, state string, by, deputy wire.Pseudonym) map[string]any {
	return map[string]any{
		"id": wire.NewID(), "kind": "tool", "name": name, "subject": name, "state": state, "area": areaOf(by),
		"owner": by, "responsible": deputy, "purpose": "operations", "risk_class": "limited",
		"created": "2026-01-14T12:00:00Z",
	}
}
