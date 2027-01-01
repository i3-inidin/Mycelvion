// Tests of the stand-in for K03: whatever a test allows, a purpose can rule it out.

package trusttest_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestAPurposeRulesOutWhatItIsNotFor(t *testing.T) {
	kernel := trusttest.New(t)
	kernel.Rules.Allow(func(trusttest.Asked) bool { return true })
	agent := &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp44"}
	through := &callctx.Actor{Subject: "s-k05"}
	for name, each := range map[string]struct {
		caller, purpose, class string
		actor                  *callctx.Actor
		want                   bool
	}{
		"a person who asks":               {"k09", "answer-question", "restricted", nil, true},
		"a component between":             {"k09", "operations", "internal", through, true},
		"an agent for a person":           {"k11", "act-on-behalf", "confidential", agent, true},
		"the purpose of a component":      {"k10", "system.agent-test", "", nil, false},
		"a purpose that nobody knows":     {"k10", "answer", "", nil, false},
		"a class that the purpose lacks":  {"k09", "operations", "confidential", nil, false},
		"an agent where none may be":      {"k10", "operations", "", agent, false},
		"an action to answer a question":  {"k11", "answer-question", "internal", nil, false},
		"a token to answer a question":    {"k19", "answer-question", "internal", nil, false},
		"a question without a data class": {"k10", "operations", "", nil, true},
	} {
		session := kernel.Issuer.Session(callctx.Token{Subject: person, Actor: each.actor})
		calls := kernel.Client(each.caller, decision.Provider(kernel.Rules.Address), session)
		question := decision.Question{Action: "read", Resource: decision.Resource{Type: "KnowledgeSpace", ID: "one"}}
		if each.class != "" {
			question.Resource.Attributes = map[string]any{"data_class": each.class}
		}
		ctx, end := callctx.With(t.Context(), callctx.NewCall(each.purpose))
		decided, err := decision.NewClient(calls, servicetest.Catalogue(t, each.caller)).Decide(ctx, question)
		end()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		asked := kernel.Rules.Asked()
		if last := asked[len(asked)-1]; decided.Allowed() != each.want || (last.Denied == "") != each.want ||
			last.Purpose != each.purpose {
			t.Errorf("%s: %s, %q", name, decided.Result, last.Denied)
		}
	}
}
