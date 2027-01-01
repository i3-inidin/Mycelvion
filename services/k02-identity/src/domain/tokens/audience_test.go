// Tests of which component gets tokens for which others.

package tokens_test

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// ofSession is the request of K01 for the next component of somebody who has signed in.
func (b *bench) ofSession() tokens.Request {
	return tokens.Request{
		Grant: tokens.Exchange, OfSession: true, Subject: b.begin(), Holder: k01, Audience: "k09",
	}
}

func TestAComponentGetsTokensOnlyForThoseItCalls(t *testing.T) {
	// The units have other names in their certificates.
	others := tokens.Audiences{"k01": {"k09"}, "k05": {"k09"}, "k09": {"k10"}}
	for name, each := range map[string]struct {
		request   func(b *bench) tokens.Request
		principal wire.Pseudonym
	}{
		"for itself":     {func(*bench) tokens.Request { return ownAccount("k09-sharepoint") }, "s-k09-sharepoint"},
		"with a token":   {func(b *bench) tokens.Request { return b.fromK05(given()) }, person},
		"with a session": {(*bench).ofSession, person},
	} {
		for lacking, change := range map[string]func(b *bench, request *tokens.Request){
			"another one":             func(_ *bench, request *tokens.Request) { request.Audience = "k13" },
			"without a list":          func(b *bench, _ *tokens.Request) { b.audiences = nil },
			"the lists of the others": func(b *bench, _ *tokens.Request) { b.audiences = others },
		} {
			t.Run(name+", "+lacking, func(t *testing.T) {
				b := newBench(t)
				request := each.request(b)
				b.decisions, b.sequence = nil, 0
				change(b, &request)
				issued, err := b.issue(request)
				b.expectRefusal(issued, err, "invalid_target", tokens.OtherAudience, each.principal)
			})
		}
	}
}

// The first token of a session is for K01 itself, and ends before the session.
func TestTheHolderOfASessionGetsTheNextTokenForItself(t *testing.T) {
	b := newBench(t)
	b.audiences = nil
	request := b.ofSession()
	request.Audience = "k01"
	if issued, err := b.issue(request); err != nil {
		t.Errorf("K01 for itself: %+v, %v", issued, err)
	}
	b.decisions, b.sequence = nil, 0
	further := b.fromK05(given())
	further.Audience = "k05"
	issued, err := b.issue(further)
	b.expectRefusal(issued, err, "invalid_target", tokens.OtherAudience, person)
}
