package permits_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/adapters/permits"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/orders"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// authority returns the way to the stand-in for K03 for a person, and the context of a call.
func authority(t *testing.T, kernel *trusttest.Kernel) (permits.Authority, context.Context) {
	t.Helper()
	session := kernel.Issuer.Session(callctx.Token{Subject: person})
	calls := kernel.Client("k14", decision.Provider(kernel.Rules.Address), session)
	return permits.Authority{Decisions: decision.NewClient(calls, servicetest.Catalogue(t, "k14"))}, servicetest.Run(t)
}

// cases are subjects of halts with the form that the contract of K03 has for them.
var cases = []struct {
	subject orders.Subject
	want    decision.Resource
}{
	{
		orders.Subject{Scope: halts.Installation},
		decision.Resource{Type: "HaltScope", ID: "installation", Attributes: map[string]any{"scope": "installation"}},
	},
	{
		orders.Subject{Scope: halts.Tool},
		decision.Resource{Type: "HaltScope", ID: "tool", Attributes: map[string]any{"scope": "tool"}},
	},
	{
		orders.Subject{Scope: halts.Area, Target: "sales"},
		decision.Resource{
			Type: "HaltScope", ID: "area/sales", Attributes: map[string]any{"scope": "area", "area": "sales"},
		},
	},
	{
		orders.Subject{Scope: halts.Key, Target: "k19.action-token/k19@3"},
		decision.Resource{
			Type: "HaltScope", ID: "key/k19.action-token/k19@3", Attributes: map[string]any{"scope": "key"},
		},
	},
}

// asked checks the last questions that have come to K03, one for each case.
func asked(t *testing.T, kernel *trusttest.Kernel, action string, second bool) {
	t.Helper()
	questions := kernel.Rules.Asked()
	for index, example := range cases {
		want := decision.Question{Action: action, Resource: example.want, SecondPerson: second}
		if got := questions[len(questions)-len(cases)+index].Question; !reflect.DeepEqual(got, want) {
			t.Errorf("K03 was asked %+v, expected %+v", got, want)
		}
	}
}

// Every scope is asked in the form that the contract of K03 has for it.
func TestQuestions(t *testing.T) {
	kernel := trusttest.New(t)
	asker, ctx := authority(t, kernel)
	kernel.Rules.Allow(func(asked trusttest.Asked) bool { return asked.Resource.ID != "installation" })
	subjects := make([]orders.Subject, len(cases))
	for index, example := range cases {
		subjects[index] = example.subject
		question := orders.Question{Action: orders.ToOrder, Subject: example.subject, Second: true}
		verdict, err := asker.Decide(ctx, question)
		if err != nil || verdict.Allowed != (index > 0) || verdict.Decision == "" || verdict.Evidence.Hash == "" {
			t.Errorf("%s: %+v, %v", example.want.ID, verdict, err)
		}
	}
	asked(t, kernel, "halt.order", true)
	allowed, verdict, err := asker.DecideAll(ctx, orders.ToRelease, subjects)
	if err != nil || !reflect.DeepEqual(allowed, []bool{false, true, true, true}) || verdict.Decision == "" {
		t.Errorf("%v, %+v, %v", allowed, verdict, err)
	}
	asked(t, kernel, "halt.release", false)
}

// Without an answer there is no decision; a person whom K02 or K03 does not accept is refused.
func TestNoDecision(t *testing.T) {
	kernel := trusttest.New(t)
	asker, ctx := authority(t, kernel)
	subject := orders.Subject{Scope: halts.Tool, Target: "mail-gateway"}
	question := orders.Question{Action: orders.ToOrder, Subject: subject}
	for reason, refusal := range map[string]bool{
		"halted.provider": false, "internal.unexpected": false, "forbidden.identity": true,
	} {
		kernel.Rules.Fail(reason)
		_, err := asker.Decide(ctx, question)
		_, _, errAll := asker.DecideAll(ctx, orders.ToOrder, []orders.Subject{question.Subject})
		var refused *orders.Refused
		for _, fault := range []error{err, errAll} {
			if _, complete := problem.As(fault); !complete || errors.As(fault, &refused) != refusal {
				t.Errorf("%s: %v", reason, fault)
			}
		}
	}
}

// K18 signs a release with both keys of its purpose.
func TestSignature(t *testing.T) {
	kernel, ctx := trusttest.New(t), servicetest.Run(t)
	calls := kernel.Client("k14", keys.Provider(kernel.Vault.Address), nil)
	service := keys.NewService(calls, servicetest.Catalogue(t, "k14"))
	signer := permits.Signer{Keys: service.DualSigner("k14.release")}
	text, err := signer.Sign(ctx, []byte("a statement"))
	if err != nil {
		t.Fatal(err)
	}
	var set jose.SignatureSet
	if err := json.Unmarshal(text, &set); err != nil {
		t.Fatal(err)
	}
	known, err := service.KeySet(ctx, "k14.release")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := set.Verify(nil, jose.KeysOf(known, "k14.release"))
	if err != nil || string(payload) != "a statement" {
		t.Errorf("payload %q, %v", payload, err)
	}
	kernel.Vault.Fail("halted.provider")
	_, err = signer.Sign(ctx, []byte("a statement"))
	if found, complete := problem.As(err); !complete || found.Code != "k14.halted.keys" {
		t.Errorf("without K18: %v", err)
	}
}
