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
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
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
	ctx      context.Context
	issuer   *trusttest.Issuer
	verifier *callctx.Verifier
	k02      *openid.Provider
	code     string
	proof    signin.Proof
}

// newVisit takes the browser of a person to K02 and back.
func newVisit(t *testing.T) *visit {
	t.Helper()
	kernel := trusttest.New(t)
	kernel.Issuer.Visit(trusttest.Visitor{Person: person, Areas: []wire.Area{"default", "works"}})
	calls := kernel.Client("k01", tokens.Provider(kernel.Issuer.Address), nil)
	made := &visit{ctx: servicetest.Run(t), issuer: kernel.Issuer, verifier: kernel.Issuer.Verifier("k01")}
	made.k02 = connect(t, calls, kernel.Issuer.Address, made.verifier)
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
	begun := arrival.Session
	if begun.Person != person || arrival.Token.Subject != person || begun.ID == "" || arrival.Identity == "" {
		t.Errorf("the session is %+v", begun)
	}
	if !slices.Equal(begun.Areas, []wire.Area{"default", "works"}) || begun.Area != "default" {
		t.Errorf("the person is in %q of %q", begun.Area, begun.Areas)
	}
	if begun.SignedIn.IsZero() || !begun.Ends.After(begun.SignedIn) || begun.Idle < 5*time.Minute {
		t.Errorf("the session is from %s to %s", begun.SignedIn, begun.Ends)
	}
	_, err = visit.k02.Redeem(visit.ctx, visit.code, visit.proof)
	refusal, isProblem := problem.As(err)
	if !errors.Is(err, signin.ErrStale) || !isProblem || refusal.First().Code != "k02.forbidden.denied" {
		t.Errorf("the code is good twice, or the refusal of K02 is lost: %v", err)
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

// After an emergency rotation K02 signs at once with a key that K01 does not have yet. That is no reason to refuse
// an id_token, and neither is it when nobody says which keys count.
func TestAnIdentityByANewKey(t *testing.T) {
	visit := newVisit(t)
	published := visit.verifier.Keys
	visit.verifier.Keys = func(ctx context.Context, check func(jose.KeySet) error) error {
		if err := check(jose.KeySet{}); !errors.Is(err, jose.ErrUnknownKey) {
			t.Errorf("the old keys give %v", err)
		}
		return published(ctx, check)
	}
	if _, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof); err != nil {
		t.Errorf("with a new key: %v", err)
	}
	visit = newVisit(t)
	published, asked := visit.verifier.Keys, 0
	visit.verifier.Keys = func(ctx context.Context, check func(jose.KeySet) error) error {
		if asked++; asked == 1 { // for the access token, which K01 reads first
			return published(ctx, check)
		}
		return jose.ErrNoKeys
	}
	_, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof)
	if failure, isProblem := problem.As(err); !isProblem || failure.Code != "k01.halted.provider" || asked != 2 {
		t.Errorf("without keys: %v", err)
	}
}

func TestSomebodyWhoIsCutOffDoesNotArrive(t *testing.T) {
	visit := newVisit(t)
	visit.issuer.Revoke("principal", person)
	if _, err := visit.k02.Redeem(visit.ctx, visit.code, visit.proof); !errors.Is(err, signin.ErrRefused) {
		t.Errorf("K01 lets them in: %v", err)
	}
}
