// Test of all connections at once: a unit that runs as in production answers a person's request
// through halt state, tokens, decision, keys and evidence.

package trust_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	person = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent  = "a-01h2xcejqtf2nbrexx3vqjhp42"
)

var testContract = contract.MustLoad([]byte(`{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"],
 "operations": [{"id": "guarded", "method": "POST", "path": "/v1/guarded",
  "security": [["accessToken", "mtls"]], "parameters": [], "request": null, "responses": {"204": {}}}]}`))

// component returns a small k09 that asks a decision before it acts, and proves what it did.
func component(t *testing.T) unit.Component {
	t.Helper()
	return unit.Component{
		Workload: "k09", Version: "1.0.0", Catalogue: servicetest.Catalogue(t, "k09"),
		Build: func(_ context.Context, base *unit.Base) (unit.Handler, error) {
			kernel, err := trust.Connect(base)
			if err != nil {
				return nil, err
			}
			chain, rules, box := kernel.Evidence(), kernel.Decisions(), kernel.Keys(false).Box("k09.data")
			guarded := func(ctx context.Context, _ *server.Request) (*server.Answer, error) {
				asked := decision.Question{Action: "read", Resource: decision.Resource{Type: "Document", ID: "1"}}
				if err := rules.Require(ctx, asked); err != nil {
					return nil, err
				}
				if _, err := box.Seal(ctx, []byte("value"), "place"); err != nil {
					return nil, err
				}
				_, err := chain.Write(ctx, evidence.Entry{
					Type: "f.retrieval.evidence", Fields: map[string]any{"decision": "allowed", "route": "index"},
				})
				return server.Empty(http.StatusNoContent), err
			}
			return base.Serve(server.Settings{
				Provided: []server.Provided{{Contract: testContract, Handlers: server.Handlers{"guarded": guarded}}},
				Verifier: kernel.Verifier(), Gate: kernel.Halts(false), Recorder: chain,
			})
		},
	}
}

func TestAPersonsRequestThroughTheWholeKernel(t *testing.T) {
	kernel := trusttest.New(t)
	started := kernel.Start(component(t), nil)
	session := kernel.Issuer.Session(callctx.Token{Subject: person})
	calls := kernel.Client("k05", client.Provider{
		Workload: "k09", Address: started.Address(), Contract: testContract,
	}, session)
	ask := func() string {
		_, err := calls.Call(servicetest.Run(t), "guarded", client.Input{}, nil)
		if err == nil {
			return ""
		}
		found, isProblem := problem.As(err)
		if !isProblem || found.Origin == nil {
			t.Fatalf("not an error of k09: %v", err)
		}
		return found.Origin.Code
	}
	if code := ask(); code != "k09.forbidden.denied" {
		t.Errorf("without a rule: %q", code)
	}
	kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Subject == person && asked.Caller == "k09" })
	if code := ask(); code != "" {
		t.Errorf("allowed: %q", code)
	}
	if entry := kernel.Chain.Only(t, "f.retrieval.evidence"); entry.Principal != person || entry.Source != "k09" {
		t.Errorf("entry %+v", entry)
	}
	kernel.Chain.Fail("halted.provider")
	if code := ask(); code != "k13.halted.provider" {
		t.Errorf("without evidence: %q", code)
	}
	kernel.Chain.Fail("")
	kernel.Halts.Set(halt.Halt{Scope: halt.Installation})
	code := ask()
	for end := time.Now().Add(10 * time.Second); code == "" && time.Now().Before(end); code = ask() {
		time.Sleep(20 * time.Millisecond)
	}
	if code != "k09.halted.halt" {
		t.Errorf("during a halt: %q", code)
	}
	if err := started.Stop(); err != nil {
		t.Errorf("ordered end gives %v", err)
	}
}

func TestWhatAnAgentDoesNotGetIsCounted(t *testing.T) {
	kernel := trusttest.New(t)
	started := kernel.Start(component(t), nil)
	calls := kernel.Client("k06", client.Provider{
		Workload: "k09", Address: started.Address(), Contract: testContract,
	}, kernel.Issuer.Session(callctx.Token{
		Subject: person, Actor: &callctx.Actor{Subject: agent, Runtime: wire.NewID()}, Delegation: wire.NewID(),
		Autonomy: "supervised", Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1},
	}))
	if _, err := calls.Call(servicetest.Run(t), "guarded", client.Input{}, nil); err == nil {
		t.Error("K09 does what no rule of K03 allows")
	}
	kernel.Collector.Await(t, "k09", `"mycelvion.k09.refusals"`,
		`{"key":"agent","value":{"stringValue":"`+agent+`"}}`,
		`{"key":"code","value":{"stringValue":"k09.forbidden.denied"}}`)
}

func TestAUnitNamesTheComponentsItWaitsFor(t *testing.T) {
	kernel, nobody := trusttest.New(t), "https://127.0.0.1:1"
	started := kernel.Start(component(t), map[string]string{"K02_ADDRESS": nobody, "K14_ADDRESS": nobody})
	want := []unit.Missing{
		{Component: "k02", Code: "k09.halted.provider"}, {Component: "k14", Code: "k09.halted.halt_state"},
	}
	report := started.Report()
	for end := time.Now().Add(10 * time.Second); !slices.Equal(report.WaitsFor, want); report = started.Report() {
		if time.Now().After(end) {
			t.Fatalf("without K02 and K14 the unit says %+v", report)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if report.Ready {
		t.Error("the unit is ready without K02 and K14")
	}
}

func TestAMissingAddressEndsTheStart(t *testing.T) {
	kernel := trusttest.New(t)
	started := kernel.Start(component(t), map[string]string{"K13_ADDRESS": "", "K14_ADDRESS": "http://k14"})
	err := started.Wait()
	if err == nil || !strings.Contains(err.Error(), "MYCELVION_K09_K13_ADDRESS") ||
		!strings.Contains(err.Error(), "MYCELVION_K09_K14_ADDRESS") {
		t.Errorf("the start ends with %v", err)
	}
}
