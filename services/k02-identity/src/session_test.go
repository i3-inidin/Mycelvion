// Tests of the session of a person at K01, from the code to the sign-out (K02 LLD part 4, 4).

package main

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/api"
)

// given is what K01 gets from the token endpoint.
type given struct {
	Access   string `json:"access_token"`
	Identity string `json:"id_token"`
	Life     int    `json:"expires_in"`
}

// askToken sends a form of K01 to the token endpoint with a proof of its key.
func (d *door) askToken(ctx context.Context, form url.Values) (answer given, failure string) {
	d.t.Helper()
	proof := httptest.NewRequest(http.MethodPost, d.unit.Address()+"/v1/token", nil)
	if err := callctx.Prove(ctx, proof, d.own); err != nil {
		d.t.Fatal(err)
	}
	failure = d.call(ctx, "k01", "token", client.Input{
		Header: http.Header{http.CanonicalHeaderKey(callctx.HeaderProof): {proof.Header.Get(callctx.HeaderProof)}},
		Raw:    []byte(form.Encode()),
	}, &answer)
	return answer, failure
}

// redeem gives K02 the code that a browser has brought.
func (d *door) redeem(ctx context.Context, code string) (given, string) {
	d.t.Helper()
	return d.askToken(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {"s-k01"}, "redirect_uri": {home},
		"code": {code}, "code_verifier": {d.verifier},
	})
}

// goOn asks for a token for K09 with the id_token of a session.
func (d *door) goOn(ctx context.Context, identity string) (given, string) {
	d.t.Helper()
	return d.askToken(ctx, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {"k09"},
		"subject_token": {identity}, "subject_token_type": {"urn:ietf:params:oauth:token-type:id_token"},
	})
}

// session signs the person in with a new browser and returns the code and what K01 gets for it.
func (d *door) session(ctx context.Context) (code string, first given) {
	d.t.Helper()
	code = d.signIn(d.browser(home), nil).Get("code")
	first, failure := d.redeem(ctx, code)
	if failure != "" || first.Identity == "" {
		d.t.Fatalf("no session: %s", failure)
	}
	return code, first
}

// claim returns a claim of an id_token as K01 reads it.
func (d *door) claim(identity, name string) string {
	d.t.Helper()
	parts := strings.Split(identity, ".")
	if len(parts) != 3 {
		d.t.Fatalf("id_token with %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		d.t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		d.t.Fatal(err)
	}
	text, _ := claims[name].(string)
	return text
}

// signOut lets a unit of K01 end the session of an id_token.
func (d *door) signOut(ctx context.Context, unit, identity string) string {
	d.t.Helper()
	return d.call(ctx, unit, "endSession", client.Input{
		Path: map[string]string{"session": d.claim(identity, "sid")},
	}, nil)
}

// followed checks that every entry so far belongs to the run and says who the person is.
func (d *door) followed(ctx context.Context, person wire.Pseudonym) {
	d.t.Helper()
	call, _ := callctx.From(ctx)
	for _, entry := range d.Chain.Entries("") {
		if entry.Run != call.Run || entry.Principal != person {
			d.t.Errorf("entry %+v", entry)
		}
	}
}

func TestAPersonWorksOverK01(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	reached := door.browser(home).Open(door.start(ctx, nil))
	if reached == nil {
		t.Fatal("the browser does not come back")
	}
	first, failure := door.redeem(ctx, reached.Query().Get("code"))
	if failure != "" {
		t.Fatalf("the code gives %s", failure)
	}
	person := door.found().Pseudonym
	if token := door.accept("k01", first.Access, door.own); token.Subject != person || token.Area != "works" ||
		token.Scope != "read:knowledge read:model" || first.Life != 300 {
		t.Errorf("first token %+v for %d s", token, first.Life)
	}
	if door.claim(first.Identity, "sub") != string(person) || door.claim(first.Identity, "nonce") != "nonce of k01" {
		t.Error("the id_token is about another sign-in")
	}
	next, failure := door.goOn(ctx, first.Identity)
	if failure != "" || next.Identity != "" {
		t.Fatalf("the session gives %s", failure)
	}
	if token := door.accept("k09", next.Access, door.own); token.Subject != person || token.Client != "s-k01" {
		t.Errorf("next token %+v", token)
	}
	door.followed(ctx, person)
	if found := door.exchanges(); !slices.Equal(found, []string{
		string(person) + " authorization_code k01 issued", string(person) + " token_exchange k09 issued",
	}) {
		t.Errorf("recorded %v", found)
	}
}

func TestAfterTheSignOutNothingGoesOn(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	_, first := door.session(ctx)
	if code := door.signOut(ctx, "k01-web", first.Identity); code != "k02.forbidden.denied" {
		t.Errorf("another unit ends the session: %q", code)
	}
	for range 2 {
		if code := door.signOut(ctx, "k01", first.Identity); code != "" {
			t.Errorf("sign-out: %s", code)
		}
	}
	if _, failure := door.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("after the sign-out: %q", failure)
	}
	person := string(door.found().Pseudonym)
	if found := door.exchanges(); !slices.Equal(found, []string{
		person + " authorization_code k01 issued", person + " token_exchange k09 refused session",
	}) {
		t.Errorf("recorded %v", found)
	}
}

func TestASessionEndsByItself(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	database, err := storetest.OpenWith(t, door.Installation, door.database, steps)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]struct {
		statement string
		failure   string
	}{
		"used 29 minutes ago": {"UPDATE session SET used = now() - interval '29 minutes'", ""},
		"used 31 minutes ago": {"UPDATE session SET used = now() - interval '31 minutes'", "invalid_grant"},
		"after eight hours":   {"UPDATE session SET ends = ends - interval '8 hours'", "invalid_grant"},
	} {
		_, first := door.session(ctx)
		if err := database.Write(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, change.statement)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, failure := door.goOn(ctx, first.Identity); failure != change.failure {
			t.Errorf("%s: %q", name, failure)
		}
	}
}

func TestACodeThatComesTwiceEndsItsSession(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	code, first := door.session(ctx)
	_, other := door.session(ctx)
	if again, failure := door.redeem(ctx, code); failure != "invalid_grant" || again.Access != "" {
		t.Errorf("the second time: %q", failure)
	}
	if _, failure := door.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("the session of the code: %q", failure)
	}
	if _, failure := door.goOn(ctx, other.Identity); failure != "" {
		t.Errorf("another session of the same person: %q", failure)
	}
}

func TestASessionEndsWithTheRightsOfThePerson(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	_, first := door.session(ctx)
	seen := ada(false, "g-works")
	seen.Subject = door.found().Subject
	door.observe(seen)
	if _, failure := door.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("suspended: %q", failure)
	}
	seen.Active = true
	door.observe(seen)
	if _, failure := door.goOn(ctx, first.Identity); failure != "invalid_grant" {
		t.Errorf("back again, without a new sign-in: %q", failure)
	}
	found, person := door.exchanges(), string(door.found().Pseudonym)
	if !slices.Equal(found[len(found)-2:], []string{
		person + " token_exchange k09 refused inactive", person + " token_exchange k09 refused revoked",
	}) {
		t.Errorf("recorded %v", found)
	}
}

func TestASessionWaitsForWhatK02Needs(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	_, first := door.session(ctx)
	for name, fail := range map[string]func(string){"K13": door.Chain.Fail, "K18": door.Vault.Fail} {
		fail("halted.provider")
		if _, failure := door.goOn(ctx, first.Identity); failure != "temporarily_unavailable" {
			t.Errorf("without %s: %q", name, failure)
		}
		fail("")
		if _, failure := door.goOn(ctx, first.Identity); failure != "" {
			t.Errorf("with %s again: %q", name, failure)
		}
	}
}

func TestK02SaysWhatAClientHasToKnow(t *testing.T) {
	stage := start(t)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		stage.unit.Address()+"/.well-known/openid-configuration", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := stage.stranger().RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var about map[string]any
	if err := json.UnmarshalRead(response.Body, &about); err != nil || about["issuer"] != stage.address {
		t.Fatalf("metadata %v, %v", about, err)
	}
	for name, operation := range map[string]string{
		"authorization_endpoint": "authorize", "token_endpoint": "token", "jwks_uri": "jwks",
		"pushed_authorization_request_endpoint": "pushAuthorization",
	} {
		found, _ := api.Identity.Operation(operation)
		if about[name] != stage.address+found.Path {
			t.Errorf("%s is %v", name, about[name])
		}
	}
}

func TestAPersonWorksWithAccountsInKeycloak(t *testing.T) {
	there := idmtest.StartKeycloak(t)
	door := &door{stage: startWith(t, connected(t, there.Issuer, there.Anchor)), verifier: strings.Repeat("v", 43)}
	door.own = door.key()
	ctx := servicetest.Run(t)
	keys, err := door.clientKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	there.Register(idmtest.Client{
		ID: "mycelvion", Redirects: []string{door.address + callbackPath + "staff"}, Keys: keys,
	})
	password := there.Hire(idmtest.Person{
		User: "ada", Display: "Ada Example", Email: "ada@example.org", Groups: []string{"/staff/works"},
	})
	door.wait("the connection to Keycloak", func() bool { return door.idms[0].State() == nil })

	browser := idmtest.NewBrowser(t, home, there.Way(), door.outside())
	if reached := browser.Open(door.start(ctx, nil)); reached != nil {
		t.Fatalf("nobody was asked for a password, and the browser goes to %s", reached)
	}
	reached := browser.Login("ada", password)
	if reached == nil {
		t.Fatalf("the browser stays on the page %q", browser.Page())
	}
	first, failure := door.redeem(ctx, reached.Query().Get("code"))
	if failure != "" {
		t.Fatalf("K01 reads %v and gets %s", reached.Query(), failure)
	}
	next, failure := door.goOn(ctx, first.Identity)
	if failure != "" {
		t.Fatalf("the session gives %s", failure)
	}
	if token := door.accept("k09", next.Access, door.own); token.Area != "works" ||
		string(token.Subject) != door.claim(first.Identity, "sub") {
		t.Errorf("token %+v", token)
	}
}
