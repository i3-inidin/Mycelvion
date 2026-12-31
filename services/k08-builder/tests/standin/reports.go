// Stand-in for K21: a test says what was noticed in an incident.

package standin

import (
	"context"
	_ "embed"
	"net/http"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/incidents"
)

//go:embed generated/k21.errors.v1.json
var reportErrors []byte

// Signal is something that a guardian has stopped in an incident.
type Signal struct {
	Tool       string
	ActionType string
}

// Reports stands in for K21.
type Reports struct {
	// Address is where the stand-in listens.
	Address string

	catalogue *problem.Catalogue

	mu      sync.Mutex
	signals map[wire.ID][]Signal
	failure string
}

// StartReports serves a K21 without incidents.
func StartReports(t *testing.T, kernel *trusttest.Kernel) *Reports {
	t.Helper()
	made := &Reports{catalogue: problem.MustLoad("k21", reportErrors), signals: map[wire.ID][]Signal{}}
	made.Address = kernel.Serve("k21", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k21"),
		Provided: []server.Provided{{
			Contract: incidents.Contract, Handlers: server.Handlers{"getIncident": made.incident},
		}},
	})
	return made
}

// Add adds an incident with its signals.
func (r *Reports) Add(incident wire.ID, signals ...Signal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.signals[incident] = signals
}

// Fail lets every question fail with a reason. An empty one ends that.
func (r *Reports) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// incident answers K08 on its own account, and nobody else.
func (r *Reports) incident(_ context.Context, request *server.Request) (*server.Answer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := wire.ID(request.Path["incident"])
	noticed, known := r.signals[id]
	switch {
	case r.failure != "":
		return nil, r.catalogue.New(r.failure)
	case request.Call.Token != nil || request.Call.Purpose != "system.incidents":
		return nil, r.catalogue.New("forbidden.denied")
	case !known:
		return nil, r.catalogue.New("invalid.not_found")
	}
	signals := make([]map[string]any, len(noticed))
	for index, each := range noticed {
		signals[index] = map[string]any{
			"id": wire.NewID(), "source": "k20", "kind": "guardian_block", "time": wire.Now(), "evidence": []any{},
		}
		if each.Tool != "" {
			signals[index]["tool"] = each.Tool
		}
		if each.ActionType != "" {
			signals[index]["action_type"] = each.ActionType
		}
	}
	return server.JSON(http.StatusOK, map[string]any{"signals": signals, "incident": map[string]any{
		"id": id, "kind": "guardian_block", "severity": "high", "state": "revalidating",
		"signals": max(1, len(noticed)), "consequences": []any{}, "owners": []any{}, "opened": wire.Now(),
		"last_signal": wire.Now(),
	}}), nil
}
