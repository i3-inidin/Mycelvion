package openid_test

import (
	"context"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const home = "https://mycelvion.example.org"

// provider returns K02 as K01 sees it, and what K01 pushes to it. K02 begins every sign-in, or refuses each.
func provider(t *testing.T, refusal *problem.Problem) (*openid.Provider, <-chan url.Values) {
	t.Helper()
	installation, pushed := servicetest.New(t), make(chan url.Values, 1)
	push := func(_ context.Context, request *server.Request) (*server.Answer, error) {
		form, err := url.ParseQuery(string(request.Body))
		pushed <- form
		if refusal != nil {
			return nil, refusal
		}
		return server.JSON(http.StatusCreated, map[string]any{
			"request_uri": "urn:ietf:params:oauth:request_uri:abc", "expires_in": 60,
		}), err
	}
	address := installation.Serve("k02", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k02"), Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"pushAuthorization": push},
			Forms: map[string]server.Form{"pushAuthorization": trusttest.OAuth},
		}},
	})
	calls := installation.Client("k01", tokens.Provider(address), nil)
	return connect(t, calls, address, &callctx.Verifier{Issuer: home}), pushed
}

// connect returns the provider for a K02 at an address.
func connect(
	t *testing.T, calls *client.Client, address string, verifier *callctx.Verifier,
) *openid.Provider {
	t.Helper()
	made, err := openid.New(
		tokens.Endpoint{Calls: calls, Address: address}, verifier, api.Catalogue)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// thumbprint returns the one of the key that a seed makes.
func thumbprint(t *testing.T, seed []byte) string {
	t.Helper()
	private, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
	if err != nil {
		t.Fatal(err)
	}
	key, err := jose.NewLocalSigner("", private)
	if err != nil {
		t.Fatal(err)
	}
	return key.Public().Thumbprint()
}

func TestACodeIsBoundToTheAttempt(t *testing.T) {
	k02, pushed := provider(t, nil)
	address, proof, err := k02.Begin(servicetest.Run(t), signin.Wish{Connection: "partners", Fresh: true}, "state")
	if err != nil {
		t.Fatal(err)
	}
	expected := home + "/v1/authorize?client_id=s-k01&request_uri=urn%3Aietf%3Aparams%3Aoauth%3Arequest_uri%3Aabc"
	if address != expected {
		t.Errorf("the browser goes to %s", address)
	}
	challenge := sha256.Sum256([]byte(proof.Verifier))
	form := <-pushed
	for name, value := range map[string]string{
		"redirect_uri": home + "/signed-in", "state": "state", "nonce": proof.Nonce, "prompt": "login",
		"idp_hint": "partners", "dpop_jkt": thumbprint(t, proof.Seed),
		"code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:]),
	} {
		if form.Get(name) != value {
			t.Errorf("K02 gets %s %q, expected %q", name, form.Get(name), value)
		}
	}
}

// The person learns what they can do, and the log what K02 has against the request.
func TestWhatK02SaysWhenItBeginsNoSignIn(t *testing.T) {
	of := servicetest.Catalogue(t, "k02")
	for name, each := range map[string]struct {
		refusal      *problem.Problem
		code, origin string
	}{
		"no such connection":     {trusttest.WrongConnection(), "invalid.connection", "k02.invalid.connection"},
		"another address of K01": {of.New("invalid.request"), "unavailable.configuration", "k02.invalid.request"},
		"K01 is not known":       {of.New("forbidden.identity"), "unavailable.configuration", "k02.forbidden.identity"},
		"K01 may not ask":        {of.New("forbidden.edge"), "unavailable.configuration", "k02.forbidden.edge"},
		"a halt behind K02":      {haltedByK13(t), "halted.provider", "k13.halted.keys"},
		"a fault behind K02":     {of.New("unavailable.provider"), "unavailable.provider", "k02.unavailable.provider"},
		"K02 is late":            {of.New("unavailable.deadline"), "halted.provider", "k02.unavailable.deadline"},
	} {
		k02, _ := provider(t, each.refusal)
		_, _, err := k02.Begin(servicetest.Run(t), signin.Wish{Connection: "partners"}, "state")
		failure, isProblem := problem.As(err)
		if !isProblem || failure.Code != "k01."+each.code || failure.First().Code != each.origin {
			t.Errorf("%s: the error is %v from %+v", name, err, failure)
			continue
		}
		if last := failure.Hops[len(failure.Hops)-1]; last.Component != "k02" || last.Code != each.refusal.Code {
			t.Errorf("%s: K02 is on the way as %+v", name, last)
		}
		if !strings.Contains(err.Error(), each.refusal.Code) {
			t.Errorf("%s: the log says %v", name, err)
		}
	}
}

// haltedByK13 returns the problem of K02 when it cannot go on without K13.
func haltedByK13(t *testing.T) *problem.Problem {
	t.Helper()
	received := servicetest.Catalogue(t, "k13").New("halted.keys")
	return servicetest.Catalogue(t, "k02").New("halted.evidence", problem.Via("k13", "writeEntry", received))
}
