// Tests of access decisions against a stand-in for K03.

package decision_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// ask returns a client of k09 for a person and the context of a call.
func ask(t *testing.T, kernel *trusttest.Kernel) (*decision.Client, context.Context) {
	t.Helper()
	session := kernel.Issuer.Session(callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41"})
	calls := kernel.Client("k09", decision.Provider(kernel.Rules.Address), session)
	return decision.NewClient(calls, servicetest.Catalogue(t, "k09")), servicetest.Run(t)
}

// question asks for reading a space.
func question(space string) decision.Question {
	return decision.Question{Action: "read", Resource: decision.Resource{Type: "KnowledgeSpace", ID: space}}
}

func TestOnlyWhatIsAllowedMayTakePlace(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Resource.ID == "handbook" })
	if err := client.Require(ctx, question("handbook")); err != nil {
		t.Errorf("allowed: %v", err)
	}
	decided, err := client.Decide(ctx, question("salaries"))
	if err != nil || decided.Allowed() {
		t.Errorf("a denial is a decision, not %v", err)
	}
	err = client.Require(ctx, question("salaries"))
	found, isProblem := problem.As(err)
	if !isProblem || found.Code != "k09.forbidden.denied" || found.Evidence == nil {
		t.Errorf("denied gives %v", err)
	}
	asked := kernel.Rules.Asked()
	if len(asked) != 3 || asked[0].Caller != "k09" || asked[0].Subject != "p-01h2xcejqtf2nbrexx3vqjhp41" {
		t.Errorf("asked %+v", asked)
	}
}

func TestManyResourcesAreDecidedInOrder(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Resource.ID != "b" })
	resources := make([]decision.Resource, 3)
	for index, id := range []string{"a", "b", "c"} {
		resources[index] = decision.Resource{Type: "Document", ID: id}
	}
	decided, err := client.DecideAll(ctx, "read", resources)
	if err != nil {
		t.Fatal(err)
	}
	if results := decided.Results; !results[0] || results[1] || !results[2] {
		t.Errorf("results %v", results)
	}
	for _, size := range []int{0, 1001} {
		if _, err := client.DecideAll(ctx, "read", make([]decision.Resource, size)); err == nil {
			t.Errorf("%d resources in one question", size)
		}
	}
}

func TestABatchCarriesDataClassAndSession(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.DataClass == "internal" && asked.Session != nil && asked.Session.UntrustedInput
	})
	question := decision.BatchQuestion{
		Action: "read", Items: []decision.Resource{{Type: "Document", ID: "a"}},
		DataClass: "internal", Session: &decision.Session{UntrustedInput: true},
	}
	if decided, err := client.DecideBatch(ctx, question); err != nil || !decided.Results[0] {
		t.Errorf("results %v, %v", decided.Results, err)
	}
	question.DataClass = "confidential"
	if decided, err := client.DecideBatch(ctx, question); err != nil || decided.Results[0] {
		t.Errorf("another data class: results %v, %v", decided.Results, err)
	}
}

func TestAnApprovalNamesWhatWaits(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.ActionType == "mail.send" && asked.SecondPerson
	})
	target := decision.Resource{Type: "Target", ID: "smtp:mailbox/invoices"}
	one := decision.Question{
		Action: "action.approve", ActionType: "mail.send", Resource: target, SecondPerson: true,
	}
	if err := client.Require(ctx, one); err != nil {
		t.Errorf("one: %v", err)
	}
	many := decision.BatchQuestion{
		Action: "action.approve", ActionType: "mail.send", Items: []decision.Resource{target}, SecondPerson: true,
	}
	if decided, err := client.DecideBatch(ctx, many); err != nil || !decided.Results[0] {
		t.Errorf("many: %v, %v", decided.Results, err)
	}
	many.ActionType = "payment.create"
	if decided, err := client.DecideBatch(ctx, many); err != nil || decided.Results[0] {
		t.Errorf("another type: %v, %v", decided.Results, err)
	}
}

func TestAQuestionKeepsEveryMemberOfTheContract(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.ActionType == "hr.leave-request" && asked.Channel == "teams"
	})
	asked := question("handbook")
	asked.Action, asked.ActionType, asked.Channel = "package.write", "hr.leave-request", "teams"
	if err := client.Require(ctx, asked); err != nil {
		t.Errorf("action type and channel do not arrive: %v", err)
	}
}

func TestSessionsComeOnlyFromTheSessionProxy(t *testing.T) {
	for name, each := range map[string]struct {
		caller, header string
		want           *decision.Session
		valid          bool
	}{
		"no session": {"k05", "", nil, true},
		"all marks": {
			"k06-proxy", "ui=1; sd=0; ee=1", &decision.Session{UntrustedInput: true, ExternalEffect: true}, true,
		},
		"other caller":   {"k05", "ui=0; sd=0; ee=0", nil, false},
		"mark is absent": {"k06-proxy", "ui=1; sd=0", nil, false},
		"no mark":        {"k06-proxy", "ui=2; sd=0; ee=0", nil, false},
	} {
		header := http.Header{}
		if each.header != "" {
			header.Set("Mycelvion-Session", each.header)
		}
		got, err := decision.SessionOf(callctx.Call{Caller: each.caller}, header)
		if (err == nil) != each.valid || (got == nil) != (each.want == nil) || got != nil && *got != *each.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestWithoutADecisionNothingIsAllowed(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	kernel.Rules.Allow(func(trusttest.Asked) bool { return true })
	kernel.Rules.Fail("halted.provider")
	err := client.Require(ctx, question("handbook"))
	found, isProblem := problem.As(err)
	if !isProblem || found.Code != "k09.halted.provider" {
		t.Errorf("without K03: %v", err)
	}
}
