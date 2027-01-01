// Tests of how the stand-in for K02 signs people in. The test plays K01 and the browser.

package trusttest_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	formType = "application/x-www-form-urlencoded"
	home     = "https://mycelvion.example.org/signed-in"
	verifier = "a-verifier-of-at-least-forty-three-characters"
)

// access plays K01 with one browser.
type access struct {
	t      *testing.T
	ctx    context.Context
	kernel *trusttest.Kernel
	calls  *client.Client
	key    *jose.LocalSigner
}

func newAccess(t *testing.T) *access {
	t.Helper()
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	kernel := trusttest.New(t)
	calls := kernel.Client("k01", tokens.Provider(kernel.Issuer.Address), nil)
	return &access{t: t, ctx: servicetest.Run(t), kernel: kernel, calls: calls, key: key}
}

// open lets the browser go to an operation and returns the address it is sent to, with its cookie.
func (a *access) open(id string, input client.Input) (next *url.URL, cookie string) {
	a.t.Helper()
	answer, err := a.calls.Call(a.ctx, id, input, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	next, err = url.Parse(answer.Header.Get("Location"))
	if err != nil || answer.Status != http.StatusFound {
		a.t.Fatalf("%s leads to %v with status %d", id, next, answer.Status)
	}
	cookie, _, _ = strings.Cut(answer.Header.Get("Set-Cookie"), ";")
	return next, cookie
}

// signIn takes the browser through a sign-in and returns with what it comes back.
func (a *access) signIn() url.Values {
	a.t.Helper()
	hash := sha256.Sum256([]byte(verifier))
	form := url.Values{
		"response_type": {"code"}, "client_id": {"s-k01"}, "redirect_uri": {home}, "scope": {"openid"},
		"state": {"state of k01"}, "nonce": {"nonce of k01"}, "dpop_jkt": {a.key.Public().Thumbprint()},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(hash[:])}, "code_challenge_method": {"S256"},
	}
	var pushed struct {
		Address string `json:"request_uri"`
	}
	input := client.Input{Raw: []byte(form.Encode()), MediaType: formType}
	if _, err := a.calls.Call(a.ctx, "pushAuthorization", input, &pushed); err != nil {
		a.t.Fatal(err)
	}
	next, cookie := a.open("authorize", client.Input{
		Query: url.Values{"client_id": {"s-k01"}, "request_uri": {pushed.Address}},
	})
	back, _ := a.open("callback", client.Input{
		Path: map[string]string{"connection": "staff"}, Query: next.Query(), Header: http.Header{"Cookie": {cookie}},
	})
	if !strings.HasPrefix(back.String(), home+"?") || back.Query().Get("state") != "state of k01" {
		a.t.Fatalf("the browser comes back to %s", back)
	}
	return back.Query()
}

// given is an answer of the token endpoint.
type given struct {
	Access   string `json:"access_token"`
	Identity string `json:"id_token"`
	Idle     int    `json:"session_idle"`
}

// ask sends a form to the token endpoint.
func (a *access) ask(form url.Values) (answer given, err error) {
	a.t.Helper()
	proof, err := http.NewRequestWithContext(a.ctx, http.MethodPost, a.kernel.Issuer.Address+"/v1/token", nil)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := callctx.Prove(a.ctx, proof, a.key); err != nil {
		a.t.Fatal(err)
	}
	_, err = a.calls.Call(a.ctx, "token", client.Input{
		Header: http.Header{http.CanonicalHeaderKey(callctx.HeaderProof): {proof.Header.Get(callctx.HeaderProof)}},
		Raw:    []byte(form.Encode()), MediaType: formType,
	}, &answer)
	return answer, err
}

// redeem asks for the first token of a session.
func (a *access) redeem(code string) (given, error) {
	a.t.Helper()
	return a.ask(url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"s-k01"}, "redirect_uri": {home}, "code": {code},
		"code_verifier": {verifier},
	})
}

// goOn asks for a further token of a session in an area.
func (a *access) goOn(identity, area string) (given, error) {
	a.t.Helper()
	return a.ask(url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {"k01"}, "area": {area},
		"subject_token": {identity}, "subject_token_type": {"urn:ietf:params:oauth:token-type:id_token"},
	})
}

func TestAVisitorSignsInAndOut(t *testing.T) {
	access := newAccess(t)
	access.kernel.Issuer.Visit(trusttest.Visitor{Person: person, Areas: []wire.Area{"default", "works"}})
	code := access.signIn().Get("code")
	first, err := access.redeem(code)
	if err != nil || first.Identity == "" || first.Idle != 1800 {
		t.Fatalf("the code gives a session for %d s, %v", first.Idle, err)
	}
	if _, err := access.redeem(code); err == nil {
		t.Error("the code is good twice")
	}
	access.kernel.Issuer.Idle(5 * time.Minute)
	next, err := access.goOn(first.Identity, "works")
	if err != nil || next.Idle != 300 {
		t.Fatalf("a further token leaves %d s, %v", next.Idle, err)
	}
	claims, err := access.kernel.Issuer.Verifier("k01").VerifyText(t.Context(), next.Access)
	if err != nil || claims.Subject != person || claims.Area != "works" {
		t.Errorf("token %+v, %v", claims, err)
	}
	if _, err := access.goOn(first.Identity, "elsewhere"); err == nil {
		t.Error("the person gets a token for an area of others")
	}
	session := access.kernel.Issuer.Sessions(person)
	access.kernel.Issuer.EndSession(person)
	if _, err := access.goOn(first.Identity, "works"); err == nil || session != 1 {
		t.Errorf("%d sessions, and the ended one goes on", session)
	}
}

func TestK02MaySendAVisitorBack(t *testing.T) {
	access := newAccess(t)
	access.kernel.Issuer.Visit(trusttest.Visitor{Failure: "access_denied"})
	if back := access.signIn(); back.Get("error") != "access_denied" || back.Has("code") {
		t.Errorf("the browser comes back with %v", back)
	}
	access.kernel.Issuer.Visit(trusttest.Visitor{Halted: true})
	if back := access.signIn(); back.Get("error") != "temporarily_unavailable" ||
		back.Get("error_class") != "halted" || back.Has("code") {
		t.Errorf("during a halt the browser comes back with %v", back)
	}
}
