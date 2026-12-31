// Tests of the rules for sessions (K02 LLD part 4, 4): each rule has a case that breaks it.

package tokens_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Open implements tokens.Sessions. The bench knows one code.
func (b *bench) Open(_ context.Context, holder tokens.Holder, code tokens.Code) (*tokens.Opened, error) {
	if code.Value != "one of the sign-in" || holder.Pseudonym() != b.session.Client {
		return nil, fmt.Errorf("%w: another code", tokens.ErrNoSession)
	}
	return &tokens.Opened{
		Session: *b.session, Class: "2", Methods: []string{"pwd", "otp"}, Nonce: "nonce of k01",
	}, b.lost
}

// Use implements tokens.Sessions.
func (b *bench) Use(_ context.Context, id wire.ID) (*tokens.Session, error) {
	if b.session == nil || b.session.ID != id {
		return nil, fmt.Errorf("%w: it has ended", tokens.ErrNoSession)
	}
	return b.session, b.lost
}

// k01 is the unit over which the person of the bench has signed in.
var k01 = tokens.Holder{Name: "k01-web", Key: firstKey}

// begin redeems the code and returns the id_token.
func (b *bench) begin() string {
	b.t.Helper()
	issued, err := b.issue(tokens.Request{
		Grant: tokens.Redeem, Holder: k01, Code: tokens.Code{Value: "one of the sign-in"},
	})
	if err != nil {
		b.t.Fatal(err)
	}
	return issued.Identity
}

// said returns the claims of an id_token that carries K02's signature.
func (b *bench) said(identity string) (claims map[string]any) {
	b.t.Helper()
	message, err := jose.VerifyCompact(identity, jose.Expectation{
		Type: "JWT", Algorithms: []jose.Algorithm{jose.MLDSA65}, Key: jose.KeysOf(b.keys, ""),
	})
	if err != nil {
		b.t.Fatal(err)
	}
	if err := json.Unmarshal(message.Payload, &claims); err != nil {
		b.t.Fatal(err)
	}
	return claims
}

func TestACodeBeginsASession(t *testing.T) {
	b := newBench(t)
	issued, err := b.issue(tokens.Request{
		Grant: tokens.Redeem, Holder: k01, Code: tokens.Code{Value: "one of the sign-in"},
	})
	if err != nil {
		t.Fatal(err)
	}
	token := b.read(issued.Text, "k01")
	if token.Subject != person || token.Area != "trade" || token.Client != "s-k01-web" ||
		token.Scope != "read:knowledge read:model" || token.AuthTime != b.session.SignedIn.Unix() {
		t.Errorf("access token %+v", token)
	}
	if issued.Idle != 10*time.Minute {
		t.Errorf("the session goes on for %s", issued.Idle)
	}
	said := b.said(issued.Identity)
	for claim, want := range map[string]any{
		"iss": address, "sub": person, "aud": "s-k01-web", "sid": string(b.session.ID), "nonce": "nonce of k01",
		"areas": "[trade works]", "auth_time": float64(b.session.SignedIn.Unix()), "acr": "2",
		"amr": "[pwd otp]", "iat": float64(token.IssuedAt), "exp": float64(b.session.Ends.Unix()),
	} {
		if fmt.Sprint(said[claim]) != fmt.Sprint(want) {
			t.Errorf("%s is %v, expected %v", claim, said[claim], want)
		}
	}
	if len(b.decisions) != 1 || b.decisions[0].Grant != tokens.Redeem || b.decisions[0].Audience != "k01" ||
		b.decisions[0].Principal != person || b.decisions[0].Token.ID != token.ID {
		t.Errorf("recorded %+v", b.decisions)
	}
}

func TestASessionGivesTokensForEveryComponent(t *testing.T) {
	b := newBench(t)
	request := tokens.Request{
		Grant: tokens.Exchange, OfSession: true, Subject: b.begin(), Audience: "k09", Area: "works",
		Holder: tokens.Holder{Name: "k01-web", Key: nextKey}, Scope: tokens.ParseScope("read:knowledge"),
	}
	issued, err := b.issue(request)
	if err != nil {
		t.Fatal(err)
	}
	token := b.read(issued.Text, "k09")
	if token.Subject != person || token.Area != "works" || token.Scope != "read:knowledge" ||
		token.AuthTime != b.session.SignedIn.Unix() || token.Confirmation.Thumbprint != nextKey {
		t.Errorf("token %+v", token)
	}
	if issued.Identity != "" || issued.Life != 5*time.Minute || issued.Idle != 10*time.Minute {
		t.Errorf("lives %s, comes with the id_token %q, and the session goes on for %s",
			issued.Life, issued.Identity, issued.Idle)
	}
	b.session.Idle = 5 * time.Minute
	if issued, err = b.issue(request); err != nil || issued.Idle != 5*time.Minute {
		t.Errorf("after a change by the operator: %+v, %v", issued, err)
	}
	b.session.Ends = time.Now().Add(2 * time.Minute)
	if issued, err = b.issue(request); err != nil || issued.Life > 2*time.Minute {
		t.Errorf("a token outlives its session: %+v, %v", issued, err)
	}
}

func TestASessionNeverGivesMore(t *testing.T) {
	stranger := newBench(t).signer
	for name, each := range map[string]struct {
		world     func(*bench, *tokens.Request)
		answer    string
		reason    tokens.Reason
		principal wire.Pseudonym
	}{
		"another code": {func(_ *bench, r *tokens.Request) {
			r.Grant, r.Code.Value = tokens.Redeem, "one that nobody gave out"
		}, "invalid_grant", tokens.BadCode, "s-k01-web"},
		"id_token of another unit": {func(_ *bench, r *tokens.Request) { r.Holder.Name = "k01-front" },
			"invalid_grant", tokens.BadSubject, "s-k01-front"},
		"access token instead": {func(b *bench, r *tokens.Request) { r.Subject = b.sign(given(), b.signer) },
			"invalid_grant", tokens.BadSubject, "s-k01-web"},
		"id_token instead": {func(_ *bench, r *tokens.Request) { r.OfSession = false },
			"invalid_grant", tokens.BadSubject, "s-k01-web"},
		"signed by a stranger": {func(b *bench, r *tokens.Request) {
			b.signer = stranger
			r.Subject = b.begin()
			b.decisions, b.sequence = nil, 0
		}, "invalid_grant", tokens.BadSubject, "s-k01-web"},
		"ended": {func(b *bench, _ *tokens.Request) { b.session = nil },
			"invalid_grant", tokens.Ended, person},
		"ends now": {func(b *bench, _ *tokens.Request) { b.session.Ends = time.Now() },
			"invalid_grant", tokens.Ended, person},
		"suspended": {func(b *bench, _ *tokens.Request) { b.person.State = directory.Suspended },
			"invalid_grant", tokens.Inactive, person},
		"cut off": {func(b *bench, _ *tokens.Request) {
			b.cutoffs = map[string]time.Time{"principal " + person: time.Now()}
		}, "invalid_grant", tokens.Revoked, person},
		"area of others": {func(_ *bench, r *tokens.Request) { r.Area = "finance" },
			"invalid_grant", tokens.OtherArea, person},
		"no area any more": {func(b *bench, _ *tokens.Request) { b.person.Areas = nil },
			"invalid_grant", tokens.OtherArea, person},
		"wider scope": {func(_ *bench, r *tokens.Request) { r.Scope = tokens.ParseScope("write:knowledge") },
			"invalid_scope", tokens.WiderScope, person},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t)
			request := tokens.Request{
				Grant: tokens.Exchange, OfSession: true, Subject: b.begin(), Holder: k01, Audience: "k09",
			}
			b.decisions, b.sequence = nil, 0
			each.world(b, &request)
			issued, err := b.issue(request)
			b.expectRefusal(issued, err, each.answer, each.reason, each.principal)
		})
	}
}

func TestWithoutTheSessionsNothingIsDecided(t *testing.T) {
	b := newBench(t)
	shown := b.begin()
	b.lost, b.decisions = errors.New("no database"), nil
	for _, request := range []tokens.Request{
		{Grant: tokens.Redeem, Holder: k01, Code: tokens.Code{Value: "one of the sign-in"}},
		{Grant: tokens.Exchange, OfSession: true, Subject: shown, Holder: k01, Audience: "k09"},
	} {
		if issued, err := b.issue(request); !errors.Is(err, b.lost) || issued != nil {
			t.Errorf("%s: %+v, %v", request.Grant, issued, err)
		}
	}
	if len(b.decisions) != 0 {
		t.Errorf("recorded %+v", b.decisions)
	}
}

// After an emergency rotation another instance signs at once with a key that this one has not read yet. Nobody may
// lose their session because of that.
func TestASessionOutlivesAnEmergencyRotation(t *testing.T) {
	away := errors.New("K18 does not answer")
	for name, each := range map[string]struct {
		world   func(*bench)
		reason  tokens.Reason
		failure error
	}{
		"the key is new":     {world: func(*bench) {}},
		"nobody has the key": {world: func(b *bench) { b.newer = jose.KeySet{} }, reason: tokens.BadSubject},
		"K18 does not say":   {world: func(b *bench) { b.noKeys = away }, failure: away},
	} {
		for _, ofSession := range []bool{true, false} {
			b := newBench(t)
			request := b.fromK05(given())
			if ofSession {
				request = tokens.Request{
					Grant: tokens.Exchange, OfSession: true, Subject: b.begin(), Holder: k01, Audience: "k09",
				}
			}
			b.decisions, b.keys = nil, jose.KeySet{}
			each.world(b)
			_, err := b.issue(request)
			var refusal *tokens.Refusal
			switch refused := errors.As(err, &refusal); {
			case refused != (each.reason != "") || refused && refusal.Reason != each.reason:
				t.Errorf("%s, of a session %t: %v", name, ofSession, err)
			case !errors.Is(err, each.failure) && !refused:
				t.Errorf("%s, of a session %t: %v instead of %v", name, ofSession, err, each.failure)
			case each.failure != nil && len(b.decisions) != 0:
				t.Errorf("%s, of a session %t: recorded %+v", name, ofSession, b.decisions)
			}
		}
	}
}
