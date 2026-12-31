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
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const home = "https://mycelvion.example.org"

// provider returns K02 as K01 sees it. K02 answers every request with a status, and sends it on.
func provider(t *testing.T, status int, answer any) (*openid.Provider, <-chan url.Values) {
	t.Helper()
	installation, pushed := servicetest.New(t), make(chan url.Values, 1)
	push := func(_ context.Context, request *server.Request) (*server.Answer, error) {
		form, err := url.ParseQuery(string(request.Body))
		pushed <- form
		return server.JSON(status, answer), err
	}
	address := installation.Serve("k02", server.Settings{
		Catalogue: servicetest.Catalogue(t, "k02"), Verifier: &callctx.Verifier{},
		Provided: []server.Provided{{
			Contract: tokens.Contract, Handlers: server.Handlers{"pushAuthorization": push},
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
	k02, pushed := provider(t, http.StatusCreated, map[string]any{
		"request_uri": "urn:ietf:params:oauth:request_uri:abc", "expires_in": 60,
	})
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

func TestWhatK02HasAgainstUsIsInTheLog(t *testing.T) {
	k02, _ := provider(t, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
	_, _, err := k02.Begin(servicetest.Run(t), signin.Wish{}, "state")
	failure, isProblem := problem.As(err)
	if !isProblem || failure.Code != "k01.unavailable.provider" || !strings.Contains(err.Error(), "invalid_client") {
		t.Errorf("the error is %v", err)
	}
}

func TestOnlyANamedConnectionCanBeWrong(t *testing.T) {
	for connection, expected := range map[string]string{
		"partners": "k01.invalid.connection", "": "k01.unavailable.provider",
	} {
		k02, _ := provider(t, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		_, _, err := k02.Begin(servicetest.Run(t), signin.Wish{Connection: connection}, "state")
		if failure, isProblem := problem.As(err); !isProblem || failure.Code != expected ||
			!strings.Contains(err.Error(), connection) {
			t.Errorf("connection %q: the error is %v", connection, err)
		}
	}
}
