// Tests of who may use conversations.

package api_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/api"
)

// Agents and service accounts are refused before anything is looked up: there is no store here.
func TestConversationsAreOnlyForPeople(t *testing.T) {
	const person wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent := &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp49"}
	callers := map[string]callctx.Token{
		"an agent":                {Subject: person, Actor: agent},
		"an agent behind a unit":  {Subject: person, Actor: &callctx.Actor{Subject: "s-k06", Actor: agent}},
		"a step without an agent": {Subject: person, Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: 1}},
		"a service account":       {Subject: "sa-01h2xcejqtf2nbrexx3vqjhp48"},
	}
	for operation, handler := range api.Conversations(nil, nil, nil) {
		for name, token := range callers {
			_, err := handler(t.Context(), &server.Request{Call: callctx.Call{Token: &token}})
			if refused, known := problem.As(err); !known || refused.Code != "k05.forbidden.denied" {
				t.Errorf("%s: %s gets %v", operation, name, err)
			}
		}
	}
}
