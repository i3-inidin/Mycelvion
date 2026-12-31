// What further tokens K02 gives for a session, and how K01 tells its failures apart.

package openid_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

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
	refuses := func(status int, code string) server.Handler {
		return func(context.Context, *server.Request) (*server.Answer, error) {
			return server.JSON(status, map[string]string{"error": code}), nil
		}
	}
	// K02 or K01 can be the first to notice that the time is over.
	late := func(context.Context, *server.Request) (*server.Answer, error) {
		return nil, servicetest.Catalogue(t, "k02").New("unavailable.deadline")
	}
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
		"it has ended":     {refuses(400, "invalid_grant"), session.ErrOver, ""},
		"it is halted":     {refuses(503, "temporarily_unavailable"), session.ErrAway, "k01.unavailable.provider"},
		"no answer":        {silent, session.ErrAway, "k01.halted.provider"},
		"no time left":     {late, session.ErrAway, "k01.halted.provider"},
		"status 500":       {broken, session.ErrAway, "k01.halted.provider"},
		"K01 is not known": {refuses(401, "invalid_client"), nil, "k01.unavailable.provider"},
		"no token":         {unreadable, nil, "k01.internal.bad_response"},
	} {
		_, err := answering(t, each.token).Renew(servicetest.Run(t), "the id_token", "works")
		failure, isProblem := problem.As(err)
		if isProblem != (each.code != "") || isProblem && failure.Code != each.code {
			t.Errorf("%s: %v", name, err)
		}
		for _, reason := range []error{session.ErrOver, session.ErrAway} {
			if errors.Is(err, reason) != (reason == each.reason) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// answering returns K02 as K01 sees it, with a token endpoint of the test. K01 does not wait long for it.
func answering(t *testing.T, token server.Handler) session.Provider {
	t.Helper()
	installation := servicetest.New(t)
	address := installation.Serve("k02", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k02"), Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"token": token},
		}},
	})
	k02 := tokens.Provider(address)
	k02.Timeout = 2 * time.Second
	keys := func(context.Context) (jose.KeySet, error) { return jose.KeySet{}, nil }
	verifier := &callctx.Verifier{Issuer: home, Audience: "k01", Keys: keys}
	return connect(t, installation.Client("k01", k02, nil), address, verifier)
}
