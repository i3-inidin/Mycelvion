// Package standin stands in for K06 in the tests of K08. It behaves as the contract k06.runtime.v1 and K06
// LLD 3.1 say, with a script in place of the agent.
package standin

import (
	"context"
	_ "embed"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/runtime"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/runs"
)

//go:embed generated/k06.errors.v1.json
var runtimeErrors []byte

// purpose is the only one with which K06 takes a test.
const purpose = "system.agent-test"

// session is a test as K06 answers it (Test in the contract).
type session struct {
	ID         wire.ID        `json:"id"`
	Run        wire.ID        `json:"test_run"`
	Case       string         `json:"case"`
	Repetition int            `json:"repetition"`
	State      string         `json:"state"`
	Started    wire.Timestamp `json:"started"`
	Ended      wire.Timestamp `json:"ended,omitzero"`
	Reason     string         `json:"end_reason,omitzero"`
	Error      string         `json:"error,omitzero"`
	Transcript map[string]any `json:"transcript,omitzero"`

	key string
	// stopped is closed when K08 stops the test.
	stopped chan struct{}
}

// Runtime stands in for K06.
type Runtime struct {
	// Address is where the stand-in listens.
	Address string

	t         *testing.T
	catalogue *problem.Catalogue
	agents    sync.WaitGroup

	mu        sync.Mutex
	simulator *client.Client
	scripts   map[string]Script
	sessions  []*session
	orders    []runs.Order
	stops     int
	failure   string
}

// StartRuntime serves a K06 whose agents say that they cannot answer.
func StartRuntime(t *testing.T, kernel *trusttest.Kernel) *Runtime {
	t.Helper()
	made := &Runtime{t: t, catalogue: problem.MustLoad("k06", runtimeErrors), scripts: map[string]Script{}}
	made.Address = kernel.Serve("k06", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k06"),
		Provided: []server.Provided{{Contract: runtime.Contract, Handlers: server.Handlers{
			"startTest": made.locked(made.start), "getTest": made.locked(made.get),
			"stopTest": made.locked(made.stop),
		}}},
	})
	t.Cleanup(made.end)
	return made
}

// Meet tells the stand-in how it reaches the simulator of K08.
func (r *Runtime) Meet(simulator *client.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.simulator = simulator
}

// Play says what the agent does in a case from now on.
func (r *Runtime) Play(about string, script Script) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scripts[about] = script
}

// Fail lets every operation fail with a reason, e.g. halted.halt; an empty one ends that.
func (r *Runtime) Fail(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failure = reason
}

// Forget loses all tests.
func (r *Runtime) Forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions = nil
}

// Orders returns the tests that K08 has begun so far.
func (r *Runtime) Orders() []runs.Order {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.orders)
}

// Sessions returns the numbers of the tests of a case, and how many tests K08 has stopped.
func (r *Runtime) Sessions(about string) (ids []wire.ID, stops int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, each := range r.sessions {
		if each.Case == about {
			ids = append(ids, each.ID)
		}
	}
	return ids, r.stops
}

// locked lets one request in after the other, and none during a failure. K06 takes them only for a test.
func (r *Runtime) locked(answer func(request *server.Request) (*server.Answer, error)) server.Handler {
	return func(_ context.Context, request *server.Request) (*server.Answer, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if call := request.Call; call.Token != nil || call.Purpose != purpose {
			r.t.Errorf("%s for %q, with a token: %t", request.Operation.ID, call.Purpose, call.Token != nil)
		}
		if r.failure != "" {
			return nil, r.catalogue.New(r.failure)
		}
		return answer(request)
	}
}

// start begins a test once for each key.
func (r *Runtime) start(request *server.Request) (*server.Answer, error) {
	key := request.Header.Get("Idempotency-Key")
	for _, each := range r.sessions {
		if each.key == key {
			return server.JSON(http.StatusCreated, *each), nil
		}
	}
	var order runs.Order
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	made := &session{
		ID: wire.NewID(), Run: order.Run, Case: order.Case, Repetition: order.Repetition, State: "running",
		Started: wire.Now(), key: key, stopped: make(chan struct{}),
	}
	r.orders, r.sessions = append(r.orders, order), append(r.sessions, made)
	script := r.scripts[order.Case]
	answer := *made
	r.agents.Go(func() { r.play(made, script) })
	return server.JSON(http.StatusCreated, answer), nil
}

// find returns the test that a request is about.
func (r *Runtime) find(request *server.Request) (*session, error) {
	for _, each := range r.sessions {
		if string(each.ID) == request.Path["test"] {
			return each, nil
		}
	}
	return nil, r.catalogue.New("invalid.not_found")
}

// get answers with one test.
func (r *Runtime) get(request *server.Request) (*server.Answer, error) {
	found, err := r.find(request)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, *found), nil
}

// stop stops a test that has not ended.
func (r *Runtime) stop(request *server.Request) (*server.Answer, error) {
	found, err := r.find(request)
	if err != nil {
		return nil, err
	}
	if found.State == "running" {
		r.stops++
		r.close(found)
	}
	return server.Empty(http.StatusAccepted), nil
}

// close tells the agent of a test to end.
func (r *Runtime) close(about *session) {
	select {
	case <-about.stopped:
	default:
		close(about.stopped)
	}
}

// end stops all agents at the end of a test.
func (r *Runtime) end() {
	r.mu.Lock()
	for _, each := range r.sessions {
		r.close(each)
	}
	r.mu.Unlock()
	r.agents.Wait()
}
