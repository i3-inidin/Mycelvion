// What a code is worth, against the stand-in for K02 that signs people in.

package openid_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/openid"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// visit is a person who has signed in at K02 and comes back with a code.
type visit struct {
	ctx    context.Context
	issuer *trusttest.Issuer
	k02    *openid.Provider
	code   string
	proof  signin.Proof
}

// newVisit takes the browser of a person to K02 and back.
func newVisit(t *testing.T) *visit {
	t.Helper()
	kernel := trusttest.New(t)
	kernel.Issuer.Visit(trusttest.Visitor{Person: person, Areas: []wire.Area{"default", "works"}})
	calls := kernel.Client("k01", tokens.Provider(kernel.Issuer.Address), nil)
	made := &visit{ctx: servicetest.Run(t), issuer: kernel.Issuer, k02: openid.New(
		tokens.Endpoint{Calls: calls, Address: kernel.Issuer.Address},
		kernel.Issuer.Verifier("k01"), servicetest.Catalogue(t, "k01"))}
	address, proof, err := made.k02.Begin(made.ctx, signin.Wish{}, "state")
	if err != nil {
		t.Fatal(err)
	}
	next, cookie := made.follow(t, calls, "authorize", client.Input{Query: queryOf(t, address)})
	back, _ := made.follow(t, calls, "callback", client.Input{
		Path: map[string]string{"connection": "staff"}, Query: queryOf(t, next),
		Header: http.Header{"Cookie": {cookie}},
	})
	made.code, made.proof = queryOf(t, back).Get("code"), proof
	return made
}

// follow opens a path of K02 and returns where it sends the browser, with the cookie it sets.
func (v *visit) follow(t *testing.T, calls *client.Client, id string, input client.Input) (next, cookie string) {
	t.Helper()
	answer, err := calls.Call(v.ctx, id, input, nil)
	if err != nil {
		t.Fatal(err)
	}
	cookie, _, _ = strings.Cut(answer.Header.Get("Set-Cookie"), ";")
	return answer.Header.Get("Location"), cookie
}

// queryOf returns the query of an address.
func queryOf(t *testing.T, address string) url.Values {
	t.Helper()
	read, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	return read.Query()
}

func TestACodeBringsAPerson(t *testing.T) {
	visit := newVisit(t)
	arrival, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof)
	if err != nil {
		t.Fatal(err)
	}
	session := arrival.Session
	if session.Person != person || arrival.Token.Subject != person || session.ID == "" || session.Identity == "" {
		t.Errorf("the session is %+v", session)
	}
	if !slices.Equal(session.Areas, []wire.Area{"default", "works"}) || session.Area != "default" {
		t.Errorf("the person is in %q of %q", session.Area, session.Areas)
	}
	if session.SignedIn.IsZero() || !session.Ends.After(session.SignedIn) {
		t.Errorf("the session is from %s to %s", session.SignedIn, session.Ends)
	}
	if _, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof); !errors.Is(err, signin.ErrStale) {
		t.Errorf("the code is good twice: %v", err)
	}
}

func TestACodeIsWorthNothingForAnotherAttempt(t *testing.T) {
	visit := newVisit(t)
	visit.proof.Verifier = strings.Repeat("v", 43)
	if _, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof); !errors.Is(err, signin.ErrStale) {
		t.Errorf("another verifier gives %v", err)
	}
	visit = newVisit(t)
	visit.proof.Nonce = "of another attempt"
	_, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof)
	if failure, isProblem := problem.As(err); !isProblem || failure.Code != "k01.internal.bad_response" {
		t.Errorf("another nonce gives %v", err)
	}
}

func TestSomebodyWhoIsCutOffDoesNotArrive(t *testing.T) {
	visit := newVisit(t)
	visit.issuer.Revoke("principal", person)
	if _, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof); !errors.Is(err, signin.ErrRefused) {
		t.Errorf("K01 lets them in: %v", err)
	}
}
