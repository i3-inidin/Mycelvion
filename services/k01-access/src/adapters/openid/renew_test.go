// What further tokens K02 gives for a session, and how K01 tells its failures apart.

package openid_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

// patience is how long K01 waits for K02 in these tests.
const patience = 2 * time.Second

func TestASessionGivesTokensUntilItEnds(t *testing.T) {
	visit := newVisit(t)
	arrival, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof)
	if err != nil {
		t.Fatal(err)
	}
	given, err := visit.k02.Renew(visit.ctx, arrival.Identity, "works")
	if err != nil {
		t.Fatal(err)
	}
	token := given.Token
	if token.Subject != person || token.Area != "works" || given.Idle != arrival.Session.Idle {
		t.Fatalf("the session gives %+v and waits for %s", token, given.Idle)
	}
	if good, err := visit.k02.Good(visit.ctx, token); !good || err != nil {
		t.Errorf("the new token is good: %t, %v", good, err)
	}
	visit.issuer.Revoke("principal", person)
	if good, err := visit.k02.Good(visit.ctx, token); good || err != nil {
		t.Errorf("a revoked token is good: %t, %v", good, err)
	}
	if _, err := visit.k02.Renew(visit.ctx, arrival.Identity, "works"); !errors.Is(err, session.ErrOver) {
		t.Errorf("a person who is cut off gets %v", err)
	}
	visit.issuer.EndSession(person)
	if _, err := visit.k02.Renew(visit.ctx, arrival.Identity, "works"); !errors.Is(err, session.ErrOver) {
		t.Errorf("a session that has ended gives %v", err)
	}
}

// The two kinds of failures of which K01 makes something: K02 has ended the session, or has not said anything
// about it. Everything else is a fault that somebody has to look for.
func TestWhatAFailureOfK02SaysAboutASession(t *testing.T) {
	silent := func(_ context.Context, request *server.Request) (*server.Answer, error) {
		<-request.Original.Context().Done() // K01 has left
		return nil, errors.New("nobody waits for this")
	}
	broken := func(context.Context, *server.Request) (*server.Answer, error) {
		return nil, errors.New("a fault of k02")
	}
	unreadable := func(context.Context, *server.Request) (*server.Answer, error) {
		return server.JSON(http.StatusOK, struct {
			Access  string `json:"access_token"`
			Type    string `json:"token_type"`
			Issued  string `json:"issued_token_type"`
			Expires int    `json:"expires_in"`
			Idle    int    `json:"session_idle"`
		}{"nothing", "DPoP", "urn:ietf:params:oauth:token-type:access_token", 300, 1800}), nil
	}
	for name, each := range map[string]struct {
		token  server.Handler
		reason error
		code   string
	}{
		"it has ended":     {refuses(t, "forbidden.denied"), session.ErrOver, "k01.forbidden.denied"},
		"it is halted":     {refuses(t, "halted.evidence"), session.ErrAway, "k01.halted.provider"},
		"it does not work": {refuses(t, "unavailable.provider"), session.ErrAway, "k01.unavailable.provider"},
		"no answer":        {silent, session.ErrAway, "k01.halted.provider"},
		"no time left":     {refuses(t, "unavailable.deadline"), session.ErrAway, "k01.halted.provider"},
		"status 500":       {broken, session.ErrAway, "k01.halted.provider"},
		"K01 is not known": {refuses(t, "forbidden.identity"), nil, "k01.unavailable.configuration"},
		"no token":         {unreadable, nil, "k01.internal.bad_response"},
	} {
		_, err := answering(t, each.token).Renew(servicetest.Run(t), "the id_token", "works")
		failure, isProblem := problem.As(err)
		if !isProblem || failure.Code != each.code {
			t.Errorf("%s: %v", name, err)
		}
		for _, reason := range []error{session.ErrOver, session.ErrAway} {
			if errors.Is(err, reason) != (reason == each.reason) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// K02 or K01 can be the first to notice that the time is over. If the run of K01 has left K02 less time than K01
// usually waits, the slow step is somewhere else.
func TestARunWithLittleTimeIsNoSilenceOfK02(t *testing.T) {
	ctx := servicetest.Run(t)
	call, _ := callctx.From(ctx)
	call.Deadline = time.Now().Add(patience / 2)
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	_, err := answering(t, refuses(t, "unavailable.deadline")).Renew(ctx, "the id_token", "works")
	failure, isProblem := problem.As(err)
	if !isProblem || failure.Code != "k01.unavailable.deadline" || !errors.Is(err, session.ErrAway) {
		t.Errorf("the error is %v", err)
	}
}

// K02 says invalid_grant for every refusal. If its own problem is a halt, it has refused nobody.
func TestAHaltIsNoDenialWhateverTheWordIs(t *testing.T) {
	halt := servicetest.Catalogue(t, "k02").New("halted.evidence")
	k02 := answering(t, func(context.Context, *server.Request) (*server.Answer, error) {
		return server.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_grant", "problem": halt}), nil
	})
	_, renewed := k02.Renew(servicetest.Run(t), "the id_token", "works")
	if !errors.Is(renewed, session.ErrAway) || errors.Is(renewed, session.ErrOver) {
		t.Errorf("the session is over: %v", renewed)
	}
	proof := signin.Proof{Verifier: strings.Repeat("v", 43), Seed: make([]byte, 32)}
	_, redeemed := k02.Redeem(servicetest.Run(t), "the code", proof)
	if errors.Is(redeemed, signin.ErrStale) {
		t.Errorf("the code is good no more: %v", redeemed)
	}
	for _, err := range []error{renewed, redeemed} {
		if failure, isProblem := problem.As(err); !isProblem || failure.Code != "k01.halted.provider" {
			t.Errorf("the error is %v", err)
		}
	}
}

// refuses returns a token endpoint that answers with an error of K02.
func refuses(t *testing.T, reason string) server.Handler {
	t.Helper()
	failure := servicetest.Catalogue(t, "k02").New(reason)
	return func(context.Context, *server.Request) (*server.Answer, error) { return nil, failure }
}

// answering returns K02 as K01 sees it, with a token endpoint of the test. K01 does not wait long for it.
func answering(t *testing.T, token server.Handler) *openid.Provider {
	t.Helper()
	installation := servicetest.New(t)
	address := installation.Serve("k02", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k02"), Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"token": token},
			Forms: map[string]server.Form{"token": trusttest.OAuth},
		}},
	})
	k02 := tokens.Provider(address)
	k02.Timeout = patience
	keys := func(context.Context) (jose.KeySet, error) { return jose.KeySet{}, nil }
	verifier := &callctx.Verifier{Issuer: home, Audience: "k01", Keys: keys}
	return connect(t, installation.Client("k01", k02, nil), address, verifier)
}
