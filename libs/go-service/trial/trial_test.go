// Test of calls with a sample.

package trial_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
)

// testContract has one operation that takes every purpose and one that fixes it.
const testContract = `{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"], "operations": [
 {"id": "read", "method": "GET", "path": "/v1/notes", "security": [["mtls"]], "request": null,
  "parameters": [{"name": "Mycelvion-Purpose", "in": "header", "required": true, "schema": "purpose"}],
  "responses": {"204": {}}},
 {"id": "take", "method": "POST", "path": "/v1/notes", "security": [["mtls"]], "request": null,
  "parameters": [{"name": "Mycelvion-Purpose", "in": "header", "required": true, "schema": "own"}],
  "responses": {"204": {}}}],
 "schemas": {"$schema": "https://json-schema.org/draft/2020-12/schema",
  "$defs": {"purpose": {"type": "string"}, "own": {"const": "system.ingest"}}}}`

func TestACallHasThePurposeThatTheContractFixes(t *testing.T) {
	installation, provided := servicetest.New(t), contract.MustLoad([]byte(testContract))
	seen := make(chan string, 1)
	handler := func(_ context.Context, request *server.Request) (*server.Answer, error) {
		seen <- request.Call.Purpose
		return server.Empty(http.StatusNoContent), nil
	}
	address := installation.Serve("k09", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k09"), Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: provided, Handlers: server.Handlers{"read": handler, "take": handler},
		}},
	})
	calls := installation.Client("k05", client.Provider{Workload: "k09", Address: address, Contract: provided}, nil)
	for id, expected := range map[string]string{"read": "operations", "take": "system.ingest"} {
		operation, known := provided.Operation(id)
		if !known {
			t.Fatalf("no operation %s", id)
		}
		if refusal, err := trial.Call(servicetest.Run(t), calls, operation); err != nil || refusal != nil {
			t.Fatalf("%s: %v, %v", id, refusal, err)
		}
		if purpose := <-seen; purpose != expected {
			t.Errorf("%s was called for %s, expected %s", id, purpose, expected)
		}
	}
}
