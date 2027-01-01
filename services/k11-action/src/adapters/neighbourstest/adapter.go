// An adapter: it takes what the real one takes, sends nothing to anybody, and says what a test wants.

package neighbourstest

import (
	"context"
	"encoding/json/jsontext"
	"maps"
	"net/http"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tools"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
)

// Connection is how an adapter has to reach a tool.
type Connection struct {
	Tool              string `json:"tool"`
	Version           string `json:"version"`
	Endpoint          string `json:"endpoint"`
	Guardian          string `json:"guardian"`
	IdempotencyHeader string `json:"idempotency_header"`
	CorrelationField  string `json:"correlation_field"`
}

// Sent is an action that an adapter has got.
type Sent struct {
	Execution   wire.ID        `json:"execution"`
	Connection  Connection     `json:"connection"`
	Action      string         `json:"action"`
	Mode        string         `json:"mode"`
	Target      string         `json:"target"`
	Resource    string         `json:"resource"`
	Parameters  jsontext.Value `json:"parameters"`
	Token       string         `json:"token"`
	Receipt     string         `json:"receipt"`
	Correlation wire.ID        `json:"correlation"`
	Key         string         `json:"idempotency_key"`
}

// Adapter is an adapter of K11.
type Adapter struct {
	neighbour

	says          map[string]any
	sent, checked []Sent
}

// NewAdapter starts an adapter with a name in its certificate. Its tool confirms every action until the test
// says something else.
func NewAdapter(t *testing.T, kernel *trusttest.Kernel, name string) *Adapter {
	t.Helper()
	made := &Adapter{neighbour: newNeighbour(t, api.Catalogue), says: map[string]any{"state": "done"}}
	made.workload = name
	made.serve(kernel, tools.Contract, server.Handlers{"performAction": made.perform, "checkTool": made.look})
	return made
}

// Say sets the outcome of every action from now on, as the contract writes it.
func (a *Adapter) Say(outcome map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.says = maps.Clone(outcome)
}

// Sent returns the actions that the adapter has got.
func (a *Adapter) Sent() []Sent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.sent)
}

// Checked returns the actions that the adapter was asked about before. A question has only a part of the members.
func (a *Adapter) Checked() []Sent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.checked)
}

// perform answers the operation performAction.
func (a *Adapter) perform(_ context.Context, request *server.Request) (*server.Answer, error) {
	var got Sent
	if err := request.Decode(&got); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sent = append(a.sent, got)
	return server.JSON(http.StatusOK, a.says), nil
}

// look answers the operation checkTool.
func (a *Adapter) look(_ context.Context, request *server.Request) (*server.Answer, error) {
	var planned Sent
	if err := request.Decode(&planned); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checked = append(a.checked, planned)
	return server.Empty(http.StatusNoContent), nil
}
