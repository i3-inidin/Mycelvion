package contracttest_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// provided has an operation for each kind of caller and a stream.
var provided = contract.MustLoad([]byte(`{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["k05", "k06"],
 "operations": [
  {"id": "ask", "method": "POST", "path": "/v1/ask", "security": [["accessToken", "mtls"]], "parameters": [],
   "request": {"required": true, "content": {"application/json": "Question"}},
   "responses": {"200": {"application/json": "Answer"}}},
  {"id": "report", "method": "PUT", "path": "/v1/reports/{id}", "security": [["mtls"]], "consumers": ["k15"],
   "parameters": [{"name": "id", "in": "path", "required": true, "schema": "Name"}],
   "request": null, "responses": {"204": {}}},
  {"id": "follow", "method": "GET", "path": "/v1/follow", "security": [["mtls"]], "parameters": [], "request": null,
   "responses": {"200": {"text/event-stream": "Name"}}, "events": {"state": "Answer"}},
  {"id": "keys", "method": "GET", "path": "/v1/keys", "security": [], "parameters": [], "request": null,
   "responses": {"200": {"application/json": "Answer"}}}],
 "schemas": {"$defs": {
  "Name": {"type": "string", "pattern": "^[a-z]{3,}$"},
  "Question": {"type": "object", "required": ["text"], "properties": {"text": {"type": "string", "minLength": 3}}},
  "Answer": {"type": "object", "required": ["state"], "properties": {"state": {"enum": ["known", "unknown"]}}}}}}`))

// known is an answer of the test contract.
var known = map[string]string{"state": "known"}

// keep leaves the settings of a server as they are; the others take a part of the frame away.
func keep(*server.Settings)              {}
func withoutGate(s *server.Settings)     { s.Gate = nil }
func withoutRecorder(s *server.Settings) { s.Recorder = nil }

// tested returns a unit whose server settings a test can spoil.
func tested(t *testing.T, handlers server.Handlers, spoil func(*server.Settings)) contracttest.Unit {
	t.Helper()
	return contracttest.Unit{DuringHalt: []string{"report"}, Component: unit.Component{
		Workload: "k09", Version: "1.0.0", Catalogue: servicetest.Catalogue(t, "k09"),
		Build: func(_ context.Context, base *unit.Base) (unit.Handler, error) {
			kernel, err := trust.Connect(base)
			if err != nil {
				return nil, err
			}
			settings := kernel.Guarded(kernel.Halts(false), server.Provided{
				Contract: provided, Handlers: handlers, DuringHalt: []string{"report"},
			})
			spoil(&settings)
			return base.Serve(settings)
		},
	}}
}

// A unit in which nothing is built keeps its contract, and so does one with working operations.
func TestUnitsThatKeepTheirContract(t *testing.T) {
	built := server.Handlers{
		"ask": func(context.Context, *server.Request) (*server.Answer, error) {
			return server.JSON(http.StatusOK, known), nil
		},
		"follow": func(context.Context, *server.Request) (*server.Answer, error) {
			return server.Stream(func(events *server.Events) error { return events.Send("state", known) }), nil
		},
	}
	for name, handlers := range map[string]server.Handlers{"nothing built": nil, "built": built} {
		t.Run(name, func(t *testing.T) { contracttest.Check(t, tested(t, handlers, keep)) })
	}
}

// A unit that needs another component from the start finds the stand-in of its test.
func TestNeighboursAreThereBeforeTheUnit(t *testing.T) {
	checked := tested(t, nil, keep)
	build := checked.Component.Build
	checked.Component.Build = func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
		if base.Settings.Address("K04_ADDRESS") == "" {
			return nil, errors.New("nobody says where K04 is")
		}
		return build(ctx, base)
	}
	checked.Neighbours = func(kernel *trusttest.Kernel) map[string]string {
		return map[string]string{"K04_ADDRESS": kernel.Rules.Address}
	}
	contracttest.Check(t, checked)
}

// Every rule of the frame that is missing shows as a fault.
func TestFaultsAreFound(t *testing.T) {
	wrong := server.Handlers{"ask": func(context.Context, *server.Request) (*server.Answer, error) {
		return server.JSON(http.StatusOK, map[string]string{"state": "perhaps"}), nil
	}}
	for name, broken := range map[string]struct {
		handlers server.Handlers
		spoil    func(*server.Settings)
		fault    string
	}{
		"answer against the contract": {wrong, keep, "ask as k05: internal.unexpected"},
		"no halts":                    {nil, withoutGate, "ask during a halt"},
		"no evidence":                 {nil, withoutRecorder, "not in the evidence chain"},
	} {
		t.Run(name, func(t *testing.T) {
			faults := contracttest.Faults(t, tested(t, broken.handlers, broken.spoil))
			if !slices.ContainsFunc(faults, func(fault string) bool { return strings.Contains(fault, broken.fault) }) {
				t.Errorf("found only %v", faults)
			}
		})
	}
}
