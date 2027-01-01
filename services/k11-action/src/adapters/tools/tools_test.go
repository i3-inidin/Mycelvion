package tools_test

import (
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tools"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// name is that of the adapter in these tests, and unknown the message about an outcome that nobody knows.
const (
	name    = "k11-adapter-smtp"
	unknown = "an adapter has not said what became of an action"
)

// The executor gets its adapters from here.
var _ execution.Adapters = (*tools.Adapters)(nil)

// stage is K11 before an adapter.
type stage struct {
	t        *testing.T
	kernel   *trusttest.Kernel
	adapter  *neighbourstest.Adapter
	adapters *tools.Adapters
	log      *servicetest.Log
}

// open starts an adapter.
func open(t *testing.T) *stage {
	t.Helper()
	made := &stage{t: t, kernel: trusttest.New(t), log: servicetest.NewLog()}
	made.adapter = neighbourstest.NewAdapter(t, made.kernel, name)
	made.reach(made.adapter.Address)
	return made
}

// reach lets K11 look for the adapter at an address. The client has the errors of K11, as in the program.
func (s *stage) reach(address string) {
	transport := s.kernel.Identity("k11").Transport(name)
	s.t.Cleanup(transport.CloseIdleConnections)
	calls := client.New(tools.Provider(name, address), transport, api.Catalogue, nil)
	s.adapters = tools.New(map[string]*client.Client{name: calls}, api.Catalogue, slog.New(s.log))
}

// within returns the context of a call of an agent.
func (s *stage) within() context.Context {
	return neighbourstest.Within(s.t, neighbourstest.StepToken(1))
}

// way leads to a mail server behind a guardian.
var way = installation.Way{
	Adapter: name, Tool: "mail-gateway", Version: "1.4.0", Endpoint: "smtp://k20-smtp.example.org:8465",
	Guardian: "k20-smtp", IdempotencyHeader: "Idempotency-Key", CorrelationField: "Message-ID",
}

// connection is the same as the adapter gets it.
var connection = neighbourstest.Connection{
	Tool: "mail-gateway", Version: "1.4.0", Endpoint: "smtp://k20-smtp.example.org:8465",
	Guardian: "k20-smtp", IdempotencyHeader: "Idempotency-Key", CorrelationField: "Message-ID",
}

// mail returns a mail on its way.
func mail() execution.Shipment {
	return execution.Shipment{
		Planned: declaration.Planned{
			Way: way, Action: "mail.send", Target: neighbourstest.Mailbox, Resource: "agents@example.org",
			Parameters: jsontext.Value(`{"body":"At noon?"}`),
		},
		Execution: wire.NewID(), Mode: "write", Token: "a.b.c", Correlation: wire.NewID(),
		Key: string(wire.NewID()) + "/3",
		Receipt: &jose.SignatureSet{
			Payload: "bWFpbA", Signatures: []jose.SetSignature{{Protected: "one", Signature: "first"}},
		},
	}
}

func TestAnAdapterGetsEverythingItNeeds(t *testing.T) {
	s := open(t)
	s.adapter.Say(map[string]any{"state": "done", "target_ref": "<one@example.org>", "status": "250"})
	sent := mail()
	said, err := s.adapters.Perform(s.within(), sent)
	if err != nil {
		t.Fatal(err)
	}
	if said != (execution.Outcome{State: execution.Done, Reference: "<one@example.org>", Status: "250"}) {
		t.Errorf("the outcome is %+v", said)
	}
	receipt, err := sent.Receipt.HeaderForm()
	if err != nil {
		t.Fatal(err)
	}
	wanted := neighbourstest.Sent{
		Execution: sent.Execution, Action: "mail.send", Mode: "write", Target: neighbourstest.Mailbox,
		Resource: "agents@example.org", Token: "a.b.c", Receipt: receipt, Correlation: sent.Correlation,
		Key: sent.Key, Connection: connection,
	}
	got := s.adapter.Sent()[0]
	if text := string(got.Parameters); text != `{"body":"At noon?"}` {
		t.Errorf("the parameters are %s", text)
	}
	if got.Parameters = nil; !same(got, wanted) {
		t.Errorf("%+v instead of %+v", got, wanted)
	}
}

// Before the token is used the adapter gets all that decides whether the action can be sent, and nothing else.
func TestAnAdapterIsAskedAboutTheWholeAction(t *testing.T) {
	s := open(t)
	planned := mail().Planned
	if err := s.adapters.Check(s.within(), planned); err != nil {
		t.Fatal(err)
	}
	wanted := neighbourstest.Sent{
		Action: "mail.send", Target: neighbourstest.Mailbox, Resource: "agents@example.org", Connection: connection,
	}
	got := s.adapter.Checked()[0]
	if !same(got, wanted) || string(got.Parameters) != string(planned.Parameters) {
		t.Errorf("%+v instead of %+v", got, wanted)
	}
	if sent := s.adapter.Sent(); len(sent) != 0 {
		t.Errorf("the question is taken for an action: %+v", sent)
	}
}

// same compares two actions without their parameters.
func same(one, other neighbourstest.Sent) bool {
	return one.Execution == other.Execution && one.Connection == other.Connection && one.Action == other.Action &&
		one.Mode == other.Mode && one.Target == other.Target && one.Resource == other.Resource &&
		one.Token == other.Token && one.Receipt == other.Receipt && one.Correlation == other.Correlation &&
		one.Key == other.Key
}

// A tool that nobody guards and that checks nothing itself learns nothing about people and agents.
func TestTokenAndReceiptStayWithK11(t *testing.T) {
	s := open(t)
	sent := mail()
	sent.Way = installation.Way{
		Adapter: name, Tool: "mail-gateway", Version: "1.4.0", Endpoint: "smtp://mail.example.org:465",
	}
	sent.Token, sent.Receipt, sent.Resource = "", nil, ""
	if _, err := s.adapters.Perform(s.within(), sent); err != nil {
		t.Fatal(err)
	}
	if got := s.adapter.Sent()[0]; got.Token != "" || got.Receipt != "" || got.Connection.Guardian != "" {
		t.Errorf("the adapter gets %+v", got)
	}
}

func TestWhatAnAdapterSaysIsTheOutcome(t *testing.T) {
	s := open(t)
	block := map[string]any{"reason": "prohibited_content", "token": wire.NewID()}
	for wanted, said := range map[execution.State]map[string]any{
		execution.Failed:     {"state": "failed", "status": "550"},
		execution.Blocked:    {"state": "blocked", "block": block},
		execution.Unresolved: {"state": "unresolved"},
	} {
		s.adapter.Say(said)
		if got, err := s.adapters.Perform(s.within(), mail()); err != nil || got.State != wanted {
			t.Errorf("%v: %+v, %v", said, got, err)
		}
	}
}

func TestAnErrorOfAnAdapterMeansThatNothingWasSent(t *testing.T) {
	s := open(t)
	for reason, wanted := range map[string]string{
		"unavailable.target": "k11.unavailable.target", "unavailable.credential": "k11.unavailable.credential",
		"unavailable.not_built": "k11.unavailable.not_built", "halted.halt": "k11.halted.halt",
		"forbidden.tool_host": "k11.forbidden.tool_host", "invalid.parameters": "k11.invalid.parameters",
		// These are faults between the units, and none of the agent.
		"invalid.request": "k11.internal.unexpected", "forbidden.edge": "k11.internal.unexpected",
	} {
		s.adapter.Fail("performAction", reason)
		s.adapter.Fail("checkTool", reason)
		_, sending := s.adapters.Perform(s.within(), mail())
		for _, err := range []error{sending, s.adapters.Check(s.within(), mail().Planned)} {
			failure, known := problem.As(err)
			if !known || failure.Code != wanted || failure.First().Code != "k11."+reason {
				t.Errorf("%s: %v", reason, err)
			}
		}
	}
}

func TestWithoutAConnectionNothingWasSent(t *testing.T) {
	s := open(t)
	another := neighbourstest.NewAdapter(t, s.kernel, "k11-adapter-rest")
	for name, address := range map[string]string{
		"nobody is there": "https://127.0.0.1:1", "somebody else is there": another.Address,
	} {
		s.reach(address)
		_, err := s.adapters.Perform(s.within(), mail())
		if failure, known := problem.As(err); !known || failure.Code != "k11.unavailable.target" {
			t.Errorf("%s: %v", name, err)
		}
	}
	unknownAdapter := mail()
	unknownAdapter.Way.Adapter = "k11-adapter-graph"
	if _, err := s.adapters.Perform(s.within(), unknownAdapter); err == nil {
		t.Error("an adapter that is not configured takes the action")
	}
	if len(another.Sent())+len(s.adapter.Sent()) > 0 {
		t.Error("an adapter has got something")
	}
}

// From here on the tool may have the action, whatever happens to the answer.
func TestALostAnswerIsUnresolved(t *testing.T) {
	s := open(t)
	if _, err := s.adapters.Perform(s.within(), mail()); err != nil {
		t.Fatal(err)
	}
	s.adapter.Delay("performAction", 5*time.Second)
	ctx, cancel := context.WithTimeout(s.within(), time.Second)
	defer cancel()
	if said, err := s.adapters.Perform(ctx, mail()); err != nil || said.State != execution.Unresolved {
		t.Errorf("no answer in time: %+v, %v", said, err)
	}
	s.adapter.Delay("performAction", 0)
	if got := len(s.adapter.Sent()); got != 2 {
		t.Errorf("the adapter has got %d actions instead of 2", got)
	}
	s.log.Attribute(t, unknown, "error")

	s.adapter.Fail("performAction", "internal.unexpected")
	if said, err := s.adapters.Perform(s.within(), mail()); err != nil || said.State != execution.Unresolved {
		t.Errorf("an adapter that has failed itself: %+v, %v", said, err)
	}
	s.reach(s.kernel.Listen(name, true, http.HandlerFunc(func(answer http.ResponseWriter, _ *http.Request) {
		answer.Header().Set("Content-Type", "application/json")
		_, _ = answer.Write([]byte(`{"state": "surely"}`))
	})))
	if said, err := s.adapters.Perform(s.within(), mail()); err != nil || said.State != execution.Unresolved {
		t.Errorf("an answer that is none: %+v, %v", said, err)
	}
}
