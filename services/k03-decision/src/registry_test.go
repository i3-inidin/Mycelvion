// Tests of the running unit with K04: which models a person may use, and what happens without K04.

package main

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/adapters/registry"
)

// large is a model that is admitted for internal content at first.
const large = "large-3"

// register is what K04 has admitted in the area of the tests: the data classes of each model, and the
// answers about agents.
type register struct {
	catalogue *problem.Catalogue

	mu      sync.Mutex
	models  map[string][]string
	agents  map[string]map[string]any
	failure string
}

// newRegister serves the admissions of K04 and returns them with their address.
func newRegister(t *testing.T, kernel *trusttest.Kernel) (*register, string) {
	t.Helper()
	made := &register{
		catalogue: servicetest.Catalogue(t, "k04"), models: map[string][]string{large: {"public", "internal"}},
		agents: map[string]map[string]any{},
	}
	return made, kernel.Serve("k04", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k04"),
		Provided: []server.Provided{{
			Contract: registry.Contract, Handlers: server.Handlers{"checkAdmission": made.check},
		}},
	})
}

// check answers the operation checkAdmission.
func (r *register) check(_ context.Context, request *server.Request) (*server.Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != "" {
		return nil, r.catalogue.New(r.failure)
	}
	if request.Call.Purpose != "system.admissions" {
		return nil, r.catalogue.New("invalid.context")
	}
	kind, subject := request.Query.Get("kind"), request.Query.Get("subject")
	classes, agent := r.models[subject], r.agents[subject]
	answer := map[string]any{"admitted": false, "state": "none", "max_age": 60}
	switch {
	case request.Query.Get("area") != "default":
	case kind == "model" && len(classes) > 0:
		answer = map[string]any{
			"admitted": true, "state": "admitted", "max_age": 60, "limits": map[string]any{"data_classes": classes},
		}
	case kind == "agent" && agent != nil:
		answer = agent
	}
	return server.JSON(http.StatusOK, answer), nil
}

// admitAgent sets what K04 answers about an agent, by its entry.
func (r *register) admitAgent(entry string, answer map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.agents[entry] = answer
}

// admit sets for which data classes a model is admitted from now on. Without one it is not any more.
func (r *register) admit(model string, classes ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.models[model] = classes
}

// fail lets every question fail with a reason.
func (r *register) fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// modelOf is what K10 says about a model.
func modelOf(id string) decision.Resource {
	return decision.Resource{Type: "Model", ID: id, Attributes: map[string]any{
		"data_classes": []string{"public", "internal", "confidential"}, "location": "eu",
	}}
}

// gateway returns what K10 asks K03 with, for a question of Anna to a model.
func (s *stage) gateway() *decision.Client {
	return decision.NewClient(s.calls("k10", callctx.Token{Subject: anna}), servicetest.Catalogue(s.t, "k10"))
}

// chooses asks as K10 does, before it chooses one of several models for content of a class.
func (s *stage) chooses(class string, models ...string) ([]bool, error) {
	s.t.Helper()
	question := decision.BatchQuestion{Action: "model.use", DataClass: class}
	for _, id := range models {
		question.Items = append(question.Items, modelOf(id))
	}
	decided, err := s.gateway().DecideBatch(under(s.t, answering), question)
	return decided.Results, err
}

// uses reports whether a model may be used for internal content.
func (s *stage) uses(model string) bool {
	s.t.Helper()
	allowed, err := s.chooses("internal", model)
	if err != nil {
		s.t.Fatal(err)
	}
	return allowed[0]
}

func TestOnlyAdmittedModelsMayBeUsed(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	// Nothing can be registered under the last name, so K04 refuses the question about it.
	models := []string{large, "small-1", "not a name"}
	for class, expected := range map[string][]bool{
		"internal": {true, false, false}, "confidential": {false, false, false},
	} {
		if allowed, err := stage.chooses(class, models...); err != nil || !slices.Equal(allowed, expected) {
			t.Errorf("%s: %v, %v", class, allowed, err)
		}
	}
	decided, err := stage.gateway().Decide(under(t, answering), decision.Question{
		Action: "model.use", Resource: modelOf("small-1"), DataClass: "internal",
	})
	if err != nil || decided.Allowed() {
		t.Fatalf("decision %+v, %v", decided, err)
	}
	if fields := stage.entry("f.access"); fields["step"] != 5.0 || fields["reason"] != "model_not_admitted" {
		t.Errorf("entry %v", fields)
	}
}

// Without the registry nobody knows which models are admitted. Everything else goes on (K03 LLD 9).
func TestWithoutTheRegistryOnlyModelsHalt(t *testing.T) {
	stage := start(t, trusttest.New(t), nil)
	stage.register.fail("halted.provider")
	_, err := stage.chooses("internal", large)
	if received, answered := client.Received(err); !answered || received.Code != "k03.halted.provider" {
		t.Errorf("without the registry: %v", err)
	}
	if entries := stage.Chain.Entries("k03.decision.batch"); len(entries) != 0 {
		t.Errorf("%d decisions that nobody got", len(entries))
	}
	decided, err := stage.asks(anna).Decide(under(t, answering), decision.Question{
		Action: "read", Resource: document("doc-1", "g-team"),
	})
	if err != nil || !decided.Allowed() {
		t.Errorf("reading without the registry: %+v, %v", decided, err)
	}
}
