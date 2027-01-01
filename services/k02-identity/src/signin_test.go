// Tests of the way of a person through the running unit (K02 LLD part 4, 3).

package main

import (
	"bytes"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
)

func TestAPersonSignsIn(t *testing.T) {
	door := openDoor(t)
	ctx, browser := servicetest.Run(t), door.browser(home)
	reached := browser.Open(door.start(ctx, nil))
	if reached == nil || reached.Query().Get("code") == "" {
		t.Fatalf("the browser ends at %v on the page %q", reached, browser.Page())
	}
	person := door.found()
	if person == nil || !slices.Equal(person.Areas, []wire.Area{"works"}) {
		t.Fatalf("person %+v", person)
	}
	call, _ := callctx.From(ctx)
	kinds := []string{}
	for _, entry := range door.Chain.Entries("") {
		if entry.Run != call.Run || entry.Purpose != call.Purpose || entry.Principal != person.Pseudonym {
			t.Errorf("entry %+v", entry)
		}
		kinds = append(kinds, entry.Type)
	}
	if !slices.Equal(kinds, []string{"k02.person", "k02.sign-in"}) {
		t.Errorf("recorded %v", kinds)
	}
	want := string(person.Pseudonym) + " staff success"
	if found := door.signIns(); !slices.Equal(found, []string{want}) {
		t.Errorf("recorded %v", found)
	}
	door.expect("k02.person.provisioned")

	if answer := door.signIn(browser, nil); answer.Get("code") == "" || answer.Has("error") {
		t.Errorf("the second time K01 reads %v", answer)
	}
	if again := door.found(); again.Version != person.Version {
		t.Error("the second sign-in changed the person")
	}
}

func TestAHaltOfTheKeyOfTheNamesKeepsNobodyOut(t *testing.T) {
	door := openDoor(t)
	if answer := door.signIn(door.browser(home), nil); answer.Get("code") == "" {
		t.Fatalf("K01 reads %v", answer)
	}
	before := door.found()
	door.Vault.HaltWrapping("k02.data")
	married := idmtest.Person{
		Subject: "7f1c", User: "ada", Display: "Ada Married", Groups: []string{"g-staff", "g-trade"},
	}
	door.idm.SignIn(married, 0)
	if answer := door.signIn(door.browser(home), nil); answer.Get("code") == "" {
		t.Fatalf("during the halt K01 reads %v", answer)
	}
	during := door.found()
	if !slices.Equal(during.Areas, []wire.Area{"trade"}) ||
		!bytes.Equal(during.Names.Fingerprint, before.Names.Fingerprint) {
		t.Errorf("during the halt %+v", during)
	}
	newcomer := married
	newcomer.Subject, newcomer.User = "4b2a", "grace"
	door.idm.SignIn(newcomer, 0)
	if answer := door.signIn(door.browser(home), nil); answer.Get("error") != "temporarily_unavailable" ||
		answer.Get("error_class") != "halted" {
		t.Errorf("for somebody new K01 reads %v", answer)
	}
	door.Vault.Release()
	door.idm.SignIn(married, 0)
	if answer := door.signIn(door.browser(home), nil); answer.Get("code") == "" {
		t.Errorf("after the halt K01 reads %v", answer)
	}
	if after := door.found(); bytes.Equal(after.Names.Fingerprint, before.Names.Fingerprint) {
		t.Error("after the halt the names are still the old ones")
	}
	known := string(before.Pseudonym) + " staff success"
	// Nothing was decided about the newcomer, so there is no entry.
	if found := door.signIns(); !slices.Equal(found, []string{known, known + "  key_halted", known}) {
		t.Errorf("recorded %q", found)
	}
}

func TestOnlyWhoMayUseThePlatformComesIn(t *testing.T) {
	door := openDoor(t)
	refused := func(change url.Values, failure, recorded string) {
		t.Helper()
		answer := door.signIn(door.browser(home), change)
		if answer.Get("error") != failure || answer.Has("code") {
			t.Errorf("K01 reads %v, expected %s", answer, failure)
		}
		if all := door.signIns(); len(all) == 0 || all[len(all)-1] != recorded {
			t.Errorf("recorded %v, expected %s", all, recorded)
		}
	}
	door.enter("g-works")
	refused(nil, "access_denied", "s-k01 staff refused not_allowed")
	door.enter("g-staff")
	refused(nil, "access_denied", "s-k01 staff refused no_area")
	door.idm.SignOut()
	refused(nil, "access_denied", "s-k01 staff refused idm_refused")
	if person := door.found(); person != nil {
		t.Errorf("the directory knows %+v", person)
	}

	door.enter("g-staff", "g-works")
	if answer := door.signIn(door.browser(home), nil); answer.Get("code") == "" {
		t.Fatalf("K01 reads %v", answer)
	}
	person := door.found()
	seen := ada(false, "g-works")
	seen.Subject = person.Subject
	door.observe(seen)
	refused(nil, "access_denied", string(person.Pseudonym)+" staff refused inactive")
	seen.Active = true
	door.observe(seen)
	refused(nil, "login_required", string(person.Pseudonym)+" staff refused cut_off")
	door.wait("a new sign-in after the cut-off", func() bool {
		return door.signIn(door.browser(home), url.Values{"prompt": {"login"}}).Get("code") != ""
	})
}

func TestAnAdministratorLearnsOfAnAnswerThatCannotBeUsed(t *testing.T) {
	door := openDoor(t)
	notice := func() bool {
		return strings.Contains(strings.Join(door.unit.Report().Notices, "\n"), "answers of staff")
	}
	if door.signIn(door.browser(home), nil).Get("code") == "" || notice() {
		t.Errorf("before that the health report says %v", door.unit.Report().Notices)
	}
	door.idm.Say(idmtest.Fault{Token: func(string) string { return "" }})
	if answer := door.signIn(door.browser(home), nil); answer.Get("error") != "server_error" || !notice() {
		t.Errorf("K01 reads %v, and the health report says %v", answer, door.unit.Report().Notices)
	}
}

func TestAnIDMThatDoesNotAcceptK02IsAMatterForAnAdministrator(t *testing.T) {
	door := openDoor(t)
	door.idm.Register(idmtest.Client{ID: "mycelvion", Redirects: []string{door.address + callbackPath + "staff"}})
	if answer := door.signIn(door.browser(home), nil); answer.Get("error") != "server_error" {
		t.Errorf("K01 reads %v", answer)
	}
	if said := strings.Join(door.unit.Report().Notices, "\n"); !strings.Contains(said, "does not accept K02") {
		t.Errorf("the health report says %q", said)
	}
	if found := door.signIns(); len(found) != 0 {
		t.Errorf("recorded %v, although nobody was refused", found)
	}
}

// Whatever needs a fresh sign-in later refers to this proof.
func TestASessionKeepsWhatProvesItsSignIn(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	proofs := map[string]bool{}
	for range 2 {
		_, first := door.session(ctx)
		var proof, class string
		var methods []string
		if err := door.inside().Write(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT assertion_hash, class, methods FROM session WHERE id = $1",
				door.claim(first.Identity, "sid")).Scan(&proof, &class, &methods)
		}); err != nil {
			t.Fatal(err)
		}
		if class != "1" || !slices.Equal(methods, []string{"pwd"}) {
			t.Errorf("signed in with %q, %v", class, methods)
		}
		proofs[proof] = true
	}
	if len(proofs) != 2 {
		t.Errorf("two sign-ins have the proofs %v", proofs)
	}
}

func TestABrowserIsToldWhatToDo(t *testing.T) {
	door := openDoor(t)
	first, second := door.browser(door.address+callbackPath), door.browser(home)
	begun := door.start(servicetest.Run(t), nil)
	back := first.Open(begun)
	if back == nil {
		t.Fatalf("the browser stays on the page %q", first.Page())
	}
	for name, address := range map[string]string{
		"a sign-in begun elsewhere":   back.String(),
		"the same request again":      begun,
		"a request that never was":    door.address + "/v1/authorize?client_id=s-k01&request_uri=x",
		"an answer without a state":   door.address + callbackPath + "staff?code=x",
		"an answer without a sign-in": door.address + callbackPath + "staff?code=x&state=y",
	} {
		if reached := second.Open(address); reached != nil || !strings.Contains(second.Page(), "start again") {
			t.Errorf("%s: the browser goes to %v and shows %q", name, reached, second.Page())
		}
	}
	if found := door.signIns(); !slices.Equal(found, []string{"s-k01 staff refused other_browser"}) {
		t.Errorf("recorded %v", found)
	}
	door.Vault.Fail("halted.provider")
	if answer := door.signIn(second, nil); answer.Get("error") != "temporarily_unavailable" ||
		answer.Get("error_class") != "halted" {
		t.Errorf("without K18 K01 reads %v", answer)
	}
}

func TestNoCodeLeavesWithoutItsEntry(t *testing.T) {
	door := openDoor(t)
	door.Chain.Fail("halted.provider")
	if answer := door.signIn(door.browser(home), nil); answer.Get("error") != "temporarily_unavailable" ||
		answer.Get("error_class") != "halted" {
		t.Errorf("without K13 K01 reads %v", answer)
	}
	door.Chain.Fail("")
	if answer := door.signIn(door.browser(home), nil); answer.Get("code") == "" {
		t.Errorf("afterwards K01 reads %v", answer)
	}
	if found := door.signIns(); len(found) != 1 {
		t.Errorf("recorded %v", found)
	}
}

func TestK01LearnsThatTheIDMIsGone(t *testing.T) {
	there := idmtest.New(t)
	there.Stop()
	door := newDoor(t, there, nil)
	if answer := door.signIn(door.browser(home), nil); answer.Get("error") != "temporarily_unavailable" ||
		answer.Has("error_class") {
		t.Errorf("K01 reads %v", answer)
	}
	if found := door.signIns(); len(found) != 0 {
		t.Errorf("recorded %v", found)
	}
}

func TestAWrongLinkIsNoFaultOfK01(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	provider := door.Client("k01", tokens.Provider(door.unit.Address()), nil)
	for code, change := range map[string]url.Values{
		"k02.invalid.connection": {"idp_hint": {"partners"}},
		"k02.invalid.request":    {"redirect_uri": {home + "/x"}},
	} {
		_, err := provider.Call(ctx, "pushAuthorization", client.Input{
			Raw: door.wish(change), MediaType: "application/x-www-form-urlencoded",
		}, nil)
		var declared *client.Declared
		if !errors.As(err, &declared) || declared.Problem == nil || declared.Problem.Code != code {
			t.Errorf("K01 reads %v instead of %s", err, code)
		}
	}
}

func TestARequestMustFitTheClient(t *testing.T) {
	door, ctx := openDoor(t), servicetest.Run(t)
	for name, test := range map[string]struct {
		component string
		change    url.Values
		failure   string
	}{
		"component that is no client": {"k05", nil, "k02.forbidden.edge"},
		"name of another client":      {"k01", url.Values{"client_id": {"s-k01-web"}}, "invalid_client"},
		"unit that is not listed":     {"k01-web", url.Values{"client_id": {"s-k01-web"}}, "invalid_client"},
		"address of somebody else":    {"k01", url.Values{"redirect_uri": {home + "/x"}}, "invalid_request"},
		"wider scope":                 {"k01", url.Values{"scope": {"openid write:model"}}, "invalid_scope"},
		"no sign-in":                  {"k01", url.Values{"scope": {"read:model"}}, "invalid_request"},
		"PKCE without a hash":         {"k01", url.Values{"code_challenge_method": {"plain"}}, "invalid_request"},
		"answer without the browser":  {"k01", url.Values{"response_mode": {"form_post"}}, "invalid_request"},
		"IDM that is not connected":   {"k01", url.Values{"idp_hint": {"partners"}}, "invalid_request"},
	} {
		if uri, failure := door.push(ctx, test.component, test.change); uri != "" || failure != test.failure {
			t.Errorf("%s: %q, %s", name, uri, failure)
		}
	}
	if uri, failure := door.push(ctx, "k01", url.Values{"scope": {"openid read:model"}}); failure != "" ||
		!strings.HasPrefix(uri, "urn:ietf:params:oauth:request_uri:") {
		t.Errorf("a request that fits: %q, %s", uri, failure)
	}
}
