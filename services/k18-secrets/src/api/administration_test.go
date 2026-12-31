// Tests of what the handlers refuse by themselves, whatever K03 says.

package api_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-secrets/src/domain/secrets"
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

// chain is an evidence chain that nobody reads.
type chain struct{ entries []secrets.Entry }

// Write implements secrets.Chain.
func (c *chain) Write(_ context.Context, entry secrets.Entry) (wire.EvidenceRef, error) {
	c.entries = append(c.entries, entry)
	return wire.EvidenceRef{Sequence: uint64(len(c.entries))}, nil
}

// WriteAll implements secrets.Chain.
func (c *chain) WriteAll(context.Context, []secrets.Entry) error { return nil }

// Since implements secrets.Chain.
func (c *chain) Since(context.Context, time.Time, func(secrets.Proven) error) error { return nil }

func TestNobodyButAPersonManagesSecrets(t *testing.T) {
	rights, proven := &generous{}, &chain{}
	handlers := api.Administration(secrets.NewAdministration(nil, nil, proven, api.Catalogue), rights)
	direct := &callctx.Actor{Subject: agent}
	assistant := &callctx.Actor{Subject: "s-k05", Actor: direct}
	for name, token := range map[string]callctx.Token{
		"an agent":                      {Subject: person, Actor: direct},
		"an agent behind the assistant": {Subject: person, Actor: assistant},
		"a service account":             {Subject: account},
	} {
		for operation, handler := range handlers {
			before := len(proven.entries)
			_, err := handler(t.Context(), &server.Request{
				Call: callctx.Call{Token: &token}, Path: map[string]string{"owner": "k10-adapter", "name": "models"},
				Body: []byte(`{"kind": "other", "value": "first", "reason": "a reason that is long enough"}`),
			})
			refused, known := problem.As(err)
			if !known || refused.Code != "k18.forbidden.denied" {
				t.Errorf("%s for %s: %v", operation, name, err)
				continue
			}
			// The frame of the unit writes the entry when a refusal has none, as that of the whole list.
			if refused.Evidence == nil != (operation == "listSecrets") {
				t.Errorf("%s for %s has the evidence %v", operation, name, refused.Evidence)
			}
			for _, entry := range proven.entries[before:] {
				if entry.Refusal != secrets.ByAgent || entry.ID() != "k10-adapter/models" {
					t.Errorf("%s for %s: entry %+v", operation, name, entry)
				}
			}
		}
	}
	if rights.asked != 0 {
		t.Errorf("K03 was asked %d times", rights.asked)
	}
}

func TestNobodyGetsAnAnswerBeforeTheStateIsKnown(t *testing.T) {
	unknown := errors.New("not compared yet")
	called := false
	handlers := api.WhenKnown(func() error { return unknown }, server.Handlers{
		"readSecretValue": func(context.Context, *server.Request) (*server.Answer, error) {
			called = true
			return server.Empty(204), nil
		},
	})
	_, err := handlers["readSecretValue"](t.Context(), &server.Request{})
	if refused, known := problem.As(err); !known || refused.Code != "k18.halted.provider" || !errors.Is(err, unknown) {
		t.Errorf("before the first comparison: %v", err)
	}
	unknown = nil
	if _, err := handlers["readSecretValue"](t.Context(), &server.Request{}); err != nil || !called {
		t.Errorf("after the first comparison: %v", err)
	}
}
