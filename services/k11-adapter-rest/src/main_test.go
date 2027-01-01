package main

import (
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets/secretstest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	nobody = "127.0.0.1:1"
	used   = "0194b0a0-0000-7000-8000-000000000001"
	guide  = `{"tool": {"id": "erp-payments", "versions": ["3.2.0"]}, "credential_header": "Authorization",
		"routes": [{
			"action": "file.write", "method": "POST", "path": "/folders/{$target}/files", "place": "location"
		}]}`
)

// The unit keeps its contracts. Neither the event transport nor the keeper of the credentials is there, which
// must not stop the unit.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  map[string]string{"EVENTS_ADDRESS": nobody, "K18_SECRETS_ADDRESS": "https://" + nobody},
	})
}

// guardian plays K20 with a tool that takes every file. It keeps the credentials that came with them.
type guardian struct {
	mu          sync.Mutex
	credentials []string
}

func (g *guardian) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Mycelvion-Guardian", "routes")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, guide)
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.credentials = append(g.credentials, r.Header.Get("Authorization"))
	w.Header().Set("Mycelvion-Guardian", "forwarded")
	w.WriteHeader(http.StatusCreated)
}

// got returns the credentials that have arrived.
func (g *guardian) got() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.credentials
}

// planned is an action before its token is used.
func planned(address, location string) map[string]any {
	return map[string]any{
		"connection": map[string]any{
			"tool": "erp-payments", "version": "3.2.0", "endpoint": address, "guardian": "k20",
		},
		"action": "file.write", "target": "files:team-notes", "resource": "team-notes",
		"parameters": map[string]any{"location": location, "name": "minutes.txt", "content": "At noon."},
	}
}

// stage is the unit with a guardian and the keeper of the credentials.
type stage struct {
	t       *testing.T
	kernel  *trusttest.Kernel
	before  *guardian
	address string
	gateway *client.Client
}

// start starts the unit.
func start(t *testing.T) *stage {
	t.Helper()
	kernel, before := trusttest.New(t), &guardian{}
	vault := secretstest.New(t, kernel.Installation)
	vault.Set("secret/k11-adapter-rest/erp-payments", "Bearer one")
	address := kernel.Listen("k20", true, before)
	unit := kernel.Start(component(), map[string]string{"EVENTS_ADDRESS": nobody, "K18_SECRETS_ADDRESS": vault.Address})
	gateway := kernel.Client("k11", client.Provider{
		Workload: workload, Address: unit.Address(), Contract: api.Tool, Timeout: 20 * time.Second,
	}, nil)
	return &stage{t: t, kernel: kernel, before: before, address: address, gateway: gateway}
}

// ask calls an operation as the gateway does. It returns the code of a refusal.
func (s *stage) ask(operation string, body map[string]any, answer any) string {
	s.t.Helper()
	ctx, cancel := callctx.With(s.t.Context(), callctx.NewCall("system.tool-call"))
	defer cancel()
	_, err := s.gateway.Call(ctx, operation, client.Input{Body: body}, answer)
	if received, refused := client.Received(err); refused {
		return received.Code
	}
	if err != nil {
		s.t.Fatal(err)
	}
	return ""
}

// decided is an action whose token is used.
func (s *stage) decided() map[string]any {
	made := planned(s.address, "team-notes")
	made["execution"], made["mode"] = "0194b0a0-0000-7000-8000-000000000009", "write"
	made["correlation"], made["idempotency_key"] = used, "0194b0a0-0000-7000-8000-000000000003/3"
	made["token"], made["receipt"] = "e30.e30.c2ln", "e30"
	return made
}

func TestAnActionGoesThroughTheUnit(t *testing.T) {
	s := start(t)
	if code := s.ask("checkTool", planned(s.address, "team-notes"), nil); code != "" || len(s.before.got()) != 0 {
		t.Fatalf("check: %q, %d requests", code, len(s.before.got()))
	}
	if code := s.ask("checkTool", planned(s.address, "elsewhere"), nil); code != "k11.invalid.parameters" {
		t.Errorf("another place: %q", code)
	}
	var outcome actions.Outcome
	if code := s.ask("performAction", s.decided(), &outcome); code != "" || outcome.State != actions.Done {
		t.Fatalf("%q, %+v", code, outcome)
	}
	if got := s.before.got(); len(got) != 1 || got[0] != "Bearer one" {
		t.Errorf("the guardian has got %q", got)
	}
}

// A halt names a tool by its ID, so it covers every version. Halts of something else stop nothing.
func TestAHaltOfWhatAnActionUsesStopsIt(t *testing.T) {
	s := start(t)
	for _, each := range []struct {
		halted halt.Halt
		// check says whether the halt also stops a check, which does not know the token.
		check bool
	}{
		{halt.Halt{Scope: halt.Installation}, true},
		{halt.Halt{Scope: halt.Tool, Target: "erp-payments"}, true},
		{halt.Halt{Scope: halt.ActionType, Target: "file.write"}, true},
		{halt.Halt{Scope: halt.Token, Target: used}, false},
	} {
		s.kernel.Halts.Set(halt.Halt{Scope: halt.Tool, Target: "crm"},
			halt.Halt{Scope: halt.ActionType, Target: "mail.send"})
		s.await("")
		s.kernel.Halts.Set(each.halted)
		s.await("k11.halted.halt")
		sent := len(s.before.got())
		performed := s.ask("performAction", s.decided(), nil)
		checked := s.ask("checkTool", planned(s.address, "team-notes"), nil) == "k11.halted.halt"
		if performed != "k11.halted.halt" || checked != each.check || len(s.before.got()) != sent {
			t.Errorf("%s: %q, check stopped %t, %d requests", each.halted.Scope, performed, checked,
				len(s.before.got())-sent)
		}
	}
}

// await waits until the unit has heard of the halts and answers an action with a code.
func (s *stage) await(code string) {
	s.t.Helper()
	end := time.Now().Add(20 * time.Second)
	for s.ask("performAction", s.decided(), nil) != code {
		if time.Now().After(end) {
			s.t.Fatalf("the unit does not follow the halts: no %q", code)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
