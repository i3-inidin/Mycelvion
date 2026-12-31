package api

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// An agent works through components, so it is not always the outermost actor of a token.
func TestTheActorIsTheAgentInTheToken(t *testing.T) {
	const (
		person = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp41")
		agent  = wire.Pseudonym("a-01h2xcejqtf2nbrexx3vqjhp42")
	)
	call := callctx.NewCall("answer")
	call.Caller = "k09"
	call.Token = &callctx.Token{Subject: person, Area: "sales", Actor: &callctx.Actor{
		Subject: "s-k05", Actor: &callctx.Actor{Subject: agent},
	}}
	answers := API{own: identity.Name{Installation: "test", Component: "k13"}}
	caller := answers.callerOf(call)
	if caller.Principal != person || caller.Actor != agent || caller.Area != "sales" || !caller.Signed ||
		caller.Name != (identity.Name{Installation: "test", Component: "k09"}) {
		t.Errorf("caller %+v", caller)
	}
}
