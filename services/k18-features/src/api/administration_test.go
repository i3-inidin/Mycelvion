// Tests of what the handlers refuse by themselves, whatever K03 says.

package api_test

import (
	"context"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

const (
	person  = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
	agent   = wire.Pseudonym("a-01h2xcejqtf2nbrexx3vqjhp42")
	account = wire.Pseudonym("sa-01h2xcejqtf2nbrexx3vqjhp43")
)

// generous is a K03 that allows everything. It counts how often it is asked.
type generous struct{ asked int }

// Require implements api.Rights.
func (g *generous) Require(context.Context, decision.Question) error {
	g.asked++
	return nil
}

// DecideAll implements api.Rights.
func (g *generous) DecideAll(_ context.Context, _ string, all []decision.Resource) (decision.Batch, error) {
	g.asked++
	return decision.Batch{Results: make([]bool, len(all))}, nil
}

func TestNobodyButAPersonSwitchesFeatures(t *testing.T) {
	catalogue, err := switches.Shipped()
	if err != nil {
		t.Fatal(err)
	}
	rights := &generous{}
	handlers := api.Administration(catalogue, nil, rights, func() error { return nil })
	direct := &callctx.Actor{Subject: agent}
	assistant := &callctx.Actor{Subject: "s-k05", Actor: direct}
	for name, token := range map[string]callctx.Token{
		"an agent":                      {Subject: person, Area: "works", Actor: direct},
		"an agent behind the assistant": {Subject: person, Area: "works", Actor: assistant},
		"a service account":             {Subject: account, Area: "works"},
	} {
		for operation, handler := range handlers {
			_, err := handler(t.Context(), &server.Request{
				Call: callctx.Call{Token: &token}, Path: map[string]string{"feature": catalogue.Features[0].ID},
				Body: []byte(`{"areas": ["works"], "reason": "a reason that is long enough"}`),
			})
			if refused, known := problem.As(err); !known || refused.Code != "k18.forbidden.denied" {
				t.Errorf("%s for %s: %v", operation, name, err)
			}
		}
	}
	if rights.asked != 0 {
		t.Errorf("K03 was asked %d times", rights.asked)
	}
}
