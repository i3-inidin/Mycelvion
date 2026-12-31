// The stage of the tests: the running adapter, a provider outside of the installation, and a K18 that
// holds the credential for it. The rest of the trust kernel are stand-ins as well.

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
	"github.com/i3-inidin/Mycelvion/libs/go-standins/site"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/adapters/secrets"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const (
	mainRef  = "secret/k10-adapter/main"
	patience = 20 * time.Second
)

// errDone ends a stream after its event done.
var errDone = errors.New("done")

// stage is a running adapter with everything around it.
type stage struct {
	*trusttest.Kernel

	t        *testing.T
	unit     *trusttest.Unit
	vault    *vault
	provider *models.Provider
	site     *site.Site
	gateway  *client.Client
}

// start runs the adapter with everything around it. The given settings replace the standard ones.
func start(t *testing.T, more map[string]string) *stage {
	t.Helper()
	made := prepare(t)
	made.begin(more)
	return made
}

// prepare starts what is around the adapter.
func prepare(t *testing.T) *stage {
	t.Helper()
	made := &stage{Kernel: trusttest.New(t), t: t, provider: models.New("first")}
	made.site, made.vault = site.Start(t, made.provider), startVault(t, made.Kernel)
	return made
}

// begin starts the adapter.
func (s *stage) begin(more map[string]string) {
	s.t.Helper()
	settings := map[string]string{
		"EVENTS_ADDRESS": "127.0.0.1:1", "K18_SECRETS_ADDRESS": s.vault.address, "TELEMETRY_INTERVAL": "1s",
	}
	maps.Copy(settings, allowing(s.t, map[string][]byte{s.site.Host: s.site.Anchor}))
	maps.Copy(settings, more)
	s.unit = s.Start(component(), settings)
	s.gateway = s.Client("k10", client.Provider{
		Workload: "k10-adapter", Address: s.unit.Address(), Contract: api.Provider, Timeout: patience,
	}, nil)
}

// allowing is the setting of an operator who allows calls to some hosts, each with its trust anchor.
func allowing(t *testing.T, hosts map[string][]byte) map[string]string {
	t.Helper()
	providers := []map[string]string{}
	for host, anchor := range hosts {
		providers = append(providers, map[string]string{"host": host, "trust_anchor": string(anchor)})
	}
	text, err := json.Marshal(map[string]any{"providers": providers})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"CONFIGURATION_FILE": file(t, text)}
}

// file writes a file that lasts as long as the test.
func file(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// target leads to a model of the provider outside.
func (s *stage) target(model string) map[string]any {
	return map[string]any{
		"provider": "example", "family": "openai-compatible", "endpoint": "https://" + s.site.Host + "/v1",
		"credential_ref": mainRef, "model": model,
	}
}

// question is a call for text to a model of the provider outside.
func (s *stage) question(model, text string) map[string]any {
	return map[string]any{
		"target": s.target(model), "max_output_tokens": 100,
		"messages": []map[string]any{{"role": "user", "content": text}},
	}
}

// over is a call for text over the interface of a family.
func (s *stage) over(family, model, text string) map[string]any {
	call, target := s.question(model, text), s.target(model)
	target["family"] = family
	call["target"] = target
	return call
}

// answer is what the gateway gets for a call: an end, or a problem instead of it.
type answer struct {
	text    string
	tools   []calls.ToolCall
	end     calls.End
	refusal *problem.Problem
}

// code returns the code of the problem, or an empty text.
func (a answer) code() string {
	if a.refusal == nil {
		return ""
	}
	return a.refusal.Code
}

// run returns a context with a call as the gateway makes it.
func (s *stage) run() context.Context {
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("system.model-call"))
	s.t.Cleanup(cancel)
	return ctx
}

// ask calls a model and reads its answer to the end. Heard, which may be nil, runs after every event.
func (s *stage) ask(ctx context.Context, call map[string]any, heard func()) answer {
	s.t.Helper()
	var got answer
	err := s.gateway.Watch(ctx, "generateAt", client.Input{Body: call}, patience, func(name string, data []byte) error {
		if heard != nil {
			defer heard()
		}
		switch name {
		case "delta":
			got.text += read[struct{ Text string }](s.t, data).Text
		case "tool_call":
			got.tools = append(got.tools, read[calls.ToolCall](s.t, data))
		case "done":
			got.end = read[calls.End](s.t, data)
			return errDone
		}
		return nil
	})
	if errors.Is(err, errDone) {
		return got
	}
	received, answered := client.Received(err)
	if !answered && ctx.Err() == nil {
		s.t.Errorf("the call ended with %v", err)
	}
	got.refusal = received
	return got
}

// read decodes JSON. The names of fields may differ in case.
func read[T any](t *testing.T, text []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(text, &value, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	return value
}

// vault plays K18 for the credentials of the adapter.
type vault struct {
	address   string
	catalogue *problem.Catalogue

	mu      sync.Mutex
	values  map[string]string
	failure string
	reads   int
}

// startVault starts a K18 that has one credential.
func startVault(t *testing.T, kernel *trusttest.Kernel) *vault {
	t.Helper()
	made := &vault{catalogue: servicetest.Catalogue(t, "k18"), values: map[string]string{"main": "first"}}
	made.address = kernel.Serve("k18-secrets", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k18"),
		Provided: []server.Provided{{
			Contract: secrets.Contract, Handlers: server.Handlers{"readSecretValue": made.read},
		}},
	})
	return made
}

// read answers the owner of a value.
func (v *vault) read(_ context.Context, request *server.Request) (*server.Answer, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.reads++
	if v.failure != "" {
		return nil, v.catalogue.New(v.failure)
	}
	owner, name := request.Path["owner"], request.Path["name"]
	value, known := v.values[name]
	if !known || owner != request.Call.Caller {
		return nil, v.catalogue.New("invalid.not_found")
	}
	return server.JSON(http.StatusOK, map[string]any{
		"ref": "secret/" + owner + "/" + name + "@1", "kind": "other", "value": value, "cache_max_s": 600,
	}), nil
}

// set replaces a value, or lets every question fail with a reason.
func (v *vault) set(name, value, failure string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.values[name], v.failure = value, failure
}

// asked returns how often a value was read.
func (v *vault) asked() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.reads
}
