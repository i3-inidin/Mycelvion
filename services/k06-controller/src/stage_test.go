// The stage of the tests of agents: the running unit with a real database, K08 that orders tests, and a runtime
// whose sandboxes exist only as names. Such a runtime is nowhere but here (guideline 6.2).

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/api"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/sandbox"
)

// members are those of a JSON object.
type members = map[string]any

// rooms implements sandbox.Runtime with names.
type rooms struct {
	mu     sync.Mutex
	claims map[string]sandbox.Claim
	// lacks is a demand that the runtime does not enforce, and broken lets every claim fail.
	lacks  sandbox.Demand
	broken bool
	// before is called at a claim as long as there is no sandbox yet, and ended has the names of all sandboxes
	// that had to go.
	before func(claim sandbox.Claim)
	ended  []string
}

func newRooms() *rooms { return &rooms{claims: map[string]sandbox.Claim{}} }

// Assures implements sandbox.Runtime.
func (r *rooms) Assures(context.Context, sandbox.Class) (sandbox.Assurance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	all := []sandbox.Demand{
		sandbox.OwnKernel, sandbox.OneProgram, sandbox.NoRights, sandbox.NoFiles, sandbox.OneWay,
		sandbox.NothingGiven, sandbox.Bounded, sandbox.OneLife,
	}
	return sandbox.Assurance{
		Isolation: "pretended",
		Enforced:  slices.DeleteFunc(all, func(each sandbox.Demand) bool { return each == r.lacks }),
	}, nil
}

// Claim implements sandbox.Runtime.
func (r *rooms) Claim(_ context.Context, claim sandbox.Claim) error {
	if r.before != nil {
		r.before(claim)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.broken {
		return errors.New("the runtime is away")
	}
	r.claims[claim.Name] = claim
	return nil
}

// End implements sandbox.Runtime.
func (r *rooms) End(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.claims, name)
	r.ended = append(r.ended, name)
	return nil
}

// List implements sandbox.Runtime.
func (r *rooms) List(context.Context) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Collect(maps.Keys(r.claims)), nil
}

// has returns what the sandbox of a session was told, if there is one.
func (r *rooms) has(id wire.ID) (sandbox.Claim, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	claim, exists := r.claims[string(id)]
	return claim, exists
}

// hadToGo reports whether somebody has wanted a sandbox to go, whether it was there or not.
func (r *rooms) hadToGo(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Contains(r.ended, name)
}

// stage is a running unit with everything around it.
type stage struct {
	*trusttest.Kernel

	t       *testing.T
	rooms   *rooms
	builder *client.Client
}

// begin runs the unit with a runtime for sandboxes.
func begin(t *testing.T, more map[string]string) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, rooms: newRooms()}
	settings := storetest.Settings(t, made.Installation)
	maps.Copy(settings, alone)
	maps.Copy(settings, more)
	address := made.Start(componentWith(made.rooms), settings).Address()
	made.builder = made.Client("k08",
		client.Provider{Workload: "k06", Address: address, Contract: api.Runtime}, nil)
	return made
}

// order is a test that K08 orders, changed as the test wants it.
func order(change members) members {
	made := members{
		"test_run": wire.NewID(), "case": "first", "repetition": 1, "model": "large-3", "purpose": "act-on-behalf",
		"tools":    []members{},
		"autonomy": "assist", "input": members{"kind": "message", "text": "What is new?"},
		"manifest": members{
			"description": "Answers questions", "instructions": "Answer.", "models": []string{"large-3", "small-1"},
			"data_classes": []string{"internal"}, "autonomy": "assist", "rule_of_two": []string{"sensitive_data"},
		},
	}
	maps.Copy(made, change)
	return made
}

// ask calls an operation for a test as K08 and returns the code of an error.
func (s *stage) ask(purpose, operation string, input client.Input) (cases.Result, string) {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall(purpose))
	defer cancel()
	var found cases.Result
	var into any = &found
	if operation == "stopTest" {
		into = nil
	}
	_, err := s.builder.Call(ctx, operation, input, into)
	if err == nil {
		return found, ""
	}
	if received, answered := client.Received(err); answered {
		return found, received.Code
	}
	return found, err.Error()
}

// starts orders a test with a key.
func (s *stage) starts(key wire.ID, wanted members) (cases.Result, string) {
	s.t.Helper()
	return s.ask(cases.Purpose, "startTest",
		client.Input{Header: http.Header{"Idempotency-Key": {string(key)}}, Body: wanted})
}

// runs orders a test that begins.
func (s *stage) runs(change members) cases.Result {
	s.t.Helper()
	made, code := s.starts(wire.NewID(), order(change))
	if code != "" {
		s.t.Fatalf("the test does not begin: %s", code)
	}
	return made
}

// gets returns a test.
func (s *stage) gets(id wire.ID) cases.Result {
	s.t.Helper()
	found, code := s.ask(cases.Purpose, "getTest", about(id))
	if code != "" {
		s.t.Fatal(code)
	}
	return found
}

// about names a test.
func about(id wire.ID) client.Input {
	return client.Input{Path: map[string]string{"test": string(id)}}
}

// until waits until something is so.
func (s *stage) until(what string, holds func() bool) {
	s.t.Helper()
	for end := time.Now().Add(patience); !holds(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			s.t.Fatalf("still not so: %s", what)
		}
	}
}
