package api

import (
	"context"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

func TestOnlyPeopleReport(t *testing.T) {
	const person, agent, service = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa", "a-aaaaaaaaaaaaaaaaaaaaaaaaaa",
		"sa-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	for name, token := range map[string]callctx.Token{
		"an agent for a person": {Subject: person, Actor: &callctx.Actor{Subject: agent}},
		"a service account":     {Subject: service},
	} {
		request := &server.Request{Call: callctx.Call{Token: &token}, Body: []byte("{}")}
		_, err := New(nil, nil, nil, nil).reportBehaviour(t.Context(), request)
		if refused, known := problem.As(err); !known || !refused.HasReason("forbidden.denied") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestK08GetsNothingWhileK02IsAway(t *testing.T) {
	away := func(context.Context) error { return Catalogue.New("halted.provider") }
	request := &server.Request{Call: callctx.Call{Caller: builder}}
	_, err := New(nil, nil, nil, away).getIncident(t.Context(), request)
	if refused, known := problem.As(err); !known || !refused.HasReason("halted.provider") {
		t.Errorf("answer %v", err)
	}
}
