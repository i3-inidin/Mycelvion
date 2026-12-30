// Tests of access decisions against a stand-in for K03.

package decision_test

import (
	"context"
	"testing"
	"time"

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

func TestTheCataloguesHoldOnlyWhileK03ConfirmsThem(t *testing.T) {
	kernel := trusttest.New(t)
	client, ctx := ask(t, kernel)
	now := time.Now()
	client.SetClock(func() time.Time { return now })
	first, err := client.Catalogues(ctx)
	if err != nil {
		t.Fatal(err)
	}
	purpose, known := first.Purpose("answer-question")
	if !known || !purpose.AgentsAllowed || len(purpose.DataClasses) == 0 || first.DataClasses[0].ID != "public" {
		t.Errorf("purpose %+v of the catalogues %+v", purpose, first)
	}
	if _, known := first.Purpose("system.catalogues"); known {
		t.Error("a purpose of components is one of people")
	}
	kernel.Rules.Fail("halted.provider")
	if _, err := client.Catalogues(ctx); err != nil {
		t.Errorf("within a minute: %v", err)
	}
	now = now.Add(time.Minute)
	_, err = client.Catalogues(ctx)
	if found, isProblem := problem.As(err); !isProblem || found.Code != "k09.halted.provider" {
		t.Errorf("not confirmed: %v", err)
	}
	kernel.Rules.Fail("")
	if again, err := client.Catalogues(ctx); err != nil || len(again.Purposes) != len(first.Purposes) {
		t.Errorf("confirmed: %d purposes, %v", len(again.Purposes), err)
	}
}
