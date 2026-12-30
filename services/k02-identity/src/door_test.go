// The door of the tests: K01 and browsers on one side of the running unit, an IDM of the customer on the
// other (K02 LLD part 4, 3).

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/adapters/idm/idmtest"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// home is where K01 takes people back.
const home = "https://k01.example.org/signed-in"

// door is an installation with an IDM at which somebody has signed in who may use the platform.
type door struct {
	*stage

	idm *idmtest.IDM
	// own and verifier are what K01 keeps until it redeems a code.
	own      *jose.LocalSigner
	verifier string
}

// newDoor runs the unit with an IDM. More is what the configuration says about the connection besides
// the sign-in.
func newDoor(t *testing.T, there *idmtest.IDM, more map[string]any) *door {
	t.Helper()
	made := &door{stage: startWith(t, connectedWith(t, there.Address, there.Anchor, more)), idm: there}
	made.own, made.verifier = made.key(), rand.Text()+rand.Text()
	return made
}

// openDoor returns a door at which somebody has signed in at the IDM.
func openDoor(t *testing.T) *door {
	t.Helper()
	return openDoorWith(t, nil)
}

// openDoorWith does the same, with more about the connection.
func openDoorWith(t *testing.T, more map[string]any) *door {
	t.Helper()
	there := idmtest.New(t)
	made := newDoor(t, there, more)
	made.wait("the connection to the IDM", func() bool { return made.idms[0].State() == nil })
	keys, err := made.clientKeys(servicetest.Run(t))
	if err != nil {
		t.Fatal(err)
	}
	there.Register(idmtest.Client{
		ID: "mycelvion", Redirects: []string{made.address + callbackPath + "staff"}, Keys: keys,
	})
	made.enter("g-staff", "g-works")
	return made
}

// enter signs somebody in at the IDM who is in the given groups there.
func (d *door) enter(groups ...string) {
	d.idm.SignIn(idmtest.Person{Subject: "7f1c", User: "ada", Display: "Ada Example", Groups: groups}, 0)
}

// push lets a component ask for a sign-in. It returns the request_uri, or the error of OAuth or the
// code of the problem.
func (d *door) push(ctx context.Context, component string, change url.Values) (uri, failure string) {
	d.t.Helper()
	challenge := sha256.Sum256([]byte(d.verifier))
	form := url.Values{
		"response_type": {"code"}, "client_id": {"s-k01"}, "redirect_uri": {home}, "scope": {"openid"},
		"state": {"state of k01"}, "nonce": {"nonce of k01"}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"dpop_jkt":       {d.own.Public().Thumbprint()},
	}
	maps.Copy(form, change)
	var answer struct {
		URI string `json:"request_uri"`
	}
	failure = d.call(ctx, component, "pushAuthorization", client.Input{Raw: []byte(form.Encode())}, &answer)
	return answer.URI, failure
}

// call lets a component call an operation of K02 with a form or without a body. It returns the error
// of OAuth or the code of the problem.
func (d *door) call(ctx context.Context, component, operation string, input client.Input, answer any) string {
	d.t.Helper()
	if input.Raw != nil {
		input.MediaType = "application/x-www-form-urlencoded"
	}
	_, err := d.Client(component, tokens.Provider(d.unit.Address()), nil).Call(ctx, operation, input, answer)
	var declared *client.Declared
	if errors.As(err, &declared) {
		var said map[string]string
		if err := json.Unmarshal(declared.Body, &said); err != nil {
			d.t.Fatal(err)
		}
		return said["error"]
	}
	if received, answered := client.Received(err); answered {
		return received.Code
	}
	if err != nil {
		d.t.Fatal(err)
	}
	return ""
}

// start returns the address to which K01 sends a browser.
func (d *door) start(ctx context.Context, change url.Values) string {
	d.t.Helper()
	uri, failure := d.push(ctx, "k01", change)
	if failure != "" {
		d.t.Fatalf("K02 does not take the request: %s", failure)
	}
	return d.address + "/v1/authorize?" + url.Values{"client_id": {"s-k01"}, "request_uri": {uri}}.Encode()
}

// edge passes on what a browser wants from K02, as the outer edge of K01 does.
type edge struct {
	inside http.RoundTripper
	host   string
}

// RoundTrip implements http.RoundTripper.
func (e edge) RoundTrip(request *http.Request) (*http.Response, error) {
	passed := request.Clone(request.Context())
	passed.URL.Host = e.host
	return e.inside.RoundTrip(passed)
}

// browser returns a new browser whose way ends where an address begins with end.
func (d *door) browser(end string) *idmtest.Browser {
	d.t.Helper()
	return idmtest.NewBrowser(d.t, end, d.idm.Way(), d.outside())
}

// outside is the way of a browser to K02 over the edge of K01.
func (s *stage) outside() map[string]http.RoundTripper {
	s.t.Helper()
	outside, err := url.Parse(s.address)
	if err != nil {
		s.t.Fatal(err)
	}
	inside, err := url.Parse(s.unit.Address())
	if err != nil {
		s.t.Fatal(err)
	}
	return map[string]http.RoundTripper{outside.Host: edge{s.stranger("k02"), inside.Host}}
}

// signIn takes a browser all the way and returns what K01 reads when it comes back.
func (d *door) signIn(browser *idmtest.Browser, change url.Values) url.Values {
	d.t.Helper()
	reached := browser.Open(d.start(servicetest.Run(d.t), change))
	if reached == nil {
		d.t.Fatalf("the browser stays on the page %q", browser.Page())
	}
	answer := reached.Query()
	if answer.Get("state") != "state of k01" || answer.Get("iss") != d.address {
		d.t.Errorf("K01 reads %v", answer)
	}
	return answer
}

// signIns returns what the evidence chain says about sign-ins, in their order: who, IDM, result and
// reason.
func (d *door) signIns() []string {
	d.t.Helper()
	var list []string
	for _, entry := range d.Chain.Entries("k02.sign-in") {
		var fields map[string]string
		if err := json.Unmarshal(entry.Fields, &fields); err != nil || fields["method"] != "oidc" {
			d.t.Fatalf("entry %v, %v", fields, err)
		}
		list = append(list, strings.TrimSpace(strings.Join([]string{
			string(entry.Principal), fields["idm"], fields["result"], fields["reason"],
		}, " ")))
	}
	return list
}

// found returns the person of the tests as the directory knows them.
func (d *door) found() *directory.Person {
	d.t.Helper()
	person, err := d.people.Find(d.t.Context(), directory.Subject{Issuer: d.idm.Address, ID: "7f1c"})
	if err != nil {
		d.t.Fatal(err)
	}
	return person
}
