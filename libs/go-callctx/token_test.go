// Tests of access tokens and proofs: each single check of K02 LLD 4.3 has a case that fails it.

package callctx

import (
	"context"
	"crypto/mldsa"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	issuer = "https://id.test"
	person = "p-01jx7k3m9q2w5e8r1t4y6u0i3a"
	agent  = "a-01jx7m2c4v6b8n0m1k3j5h7g9f"
	target = "https://k09.test/v1/retrievals?limit=5"
)

// cutoffs is a revocation list for tests, by kind and identifier.
type cutoffs struct {
	list map[string]time.Time
	err  error
}

func (c cutoffs) RevokedBefore(_ context.Context, kind, id string) (time.Time, error) {
	return c.list[kind+"/"+id], c.err
}

// setup holds an issuer, a caller with its key, and a verifier.
type setup struct {
	k02      *jose.LocalSigner
	caller   *jose.LocalSigner
	verifier *Verifier
}

func newSetup(t *testing.T) *setup {
	t.Helper()
	caller, err := jose.GenerateLocalSigner()
	if err != nil {
		t.Fatal(err)
	}
	k02 := namedSigner(t, "k02.access-token/main@1")
	keys, err := jose.NewKeySet(k02.Public())
	if err != nil {
		t.Fatal(err)
	}
	return &setup{k02: k02, caller: caller, verifier: &Verifier{
		Issuer:   issuer,
		Audience: "k09",
		Keys:     keys.Check,
		Cutoffs:  cutoffs{},
	}}
}

// claimsNow returns the claims of a person's token.
func (s *setup) claimsNow() Token {
	now := time.Now().Unix()
	return Token{
		Issuer: issuer, Subject: person, Audience: "k09", Scope: "knowledge:read", Area: "sales",
		Confirmation: Confirmation{s.caller.Public().Thumbprint()}, Client: "s-k01",
		AuthTime: now - 600, IssuedAt: now, Expires: now + 300, ID: wire.NewID(),
	}
}

// token signs claims as K02 does.
func (s *setup) token(t *testing.T, claims Token, keyType string, signer *jose.LocalSigner) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	text, err := jose.SignCompact(context.Background(), signer, jose.Header{Type: keyType}, payload)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// request returns a request with a token and a valid proof.
func (s *setup) request(t *testing.T, token string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, target, nil)
	if err := Authorize(context.Background(), request, token, s.caller); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestValidTokenGivesItsClaims(t *testing.T) {
	s := newSetup(t)
	claims := s.claimsNow()
	claims.Actor = &Actor{Subject: agent, Runtime: wire.NewID()}
	claims.Delegation, claims.Autonomy = wire.NewID(), "supervised"
	claims.Step = &Step{Plan: wire.NewID(), Number: 2, Attempt: 1}
	claims.Expires = claims.IssuedAt + 30
	token, err := s.verifier.Verify(s.request(t, s.token(t, claims, tokenType, s.k02)))
	if err != nil {
		t.Fatal(err)
	}
	if found, ok := token.Agent(); !ok || found != agent || token.Subject != person {
		t.Errorf("agent %s for %s", found, token.Subject)
	}
	if token.Acting() != agent || (&Token{}).Acting() != "" ||
		(&Token{Actor: &Actor{Subject: "s-k05"}}).Acting() != "s-k05" {
		t.Error("who acts is read wrongly")
	}
	if !token.HasScope("knowledge:read") || token.HasScope("knowledge:write") {
		t.Error("the scope is read wrongly")
	}
	if len(strings.Split(token.Signed(), ".")) != 3 {
		t.Error("the signed form is missing")
	}
	if none, err := s.verifier.Verify(httptest.NewRequest(http.MethodGet, target, nil)); none != nil || err != nil {
		t.Errorf("a request without a token gave %v, %v", none, err)
	}
}

func TestTokensThatFailACheckAreRefused(t *testing.T) {
	s := newSetup(t)
	stranger := namedSigner(t, "k02.access-token/main@1")
	otherPurpose := namedSigner(t, "k19.action-token/main@1")
	otherKey := stranger.Public().Thumbprint()
	const account = "sa-01jx7m2c4v6b8n0m1k3j5h7g9f"
	for name, attempt := range map[string]struct {
		change  func(*Token)
		signer  *jose.LocalSigner
		keyType string
	}{
		"signed with another key":       {nil, stranger, tokenType},
		"signed with a key of K19":      {nil, otherPurpose, tokenType},
		"another type":                  {nil, s.k02, "JWT"},
		"another issuer":                {func(c *Token) { c.Issuer = "https://id.other" }, s.k02, tokenType},
		"another audience":              {func(c *Token) { c.Audience = "k10" }, s.k02, tokenType},
		"expired":                       {func(c *Token) { c.IssuedAt -= 400; c.Expires -= 400 }, s.k02, tokenType},
		"from the future":               {func(c *Token) { c.IssuedAt += 120; c.Expires += 120 }, s.k02, tokenType},
		"valid for an hour":             {func(c *Token) { c.Expires += 3600 }, s.k02, tokenType},
		"bound to another key":          {func(c *Token) { c.Confirmation.Thumbprint = otherKey }, s.k02, tokenType},
		"agent without delegation":      {func(c *Token) { c.Actor = &Actor{Subject: agent} }, s.k02, tokenType},
		"service account without agent": {func(c *Token) { c.Subject = account }, s.k02, tokenType},
		"malformed subject":             {func(c *Token) { c.Subject = "alice" }, s.k02, tokenType},
	} {
		claims := s.claimsNow()
		if attempt.change != nil {
			attempt.change(&claims)
		}
		token := s.token(t, claims, attempt.keyType, attempt.signer)
		if _, err := s.verifier.Verify(s.request(t, token)); !errors.Is(err, ErrToken) {
			t.Errorf("%s: got %v, want ErrToken", name, err)
		}
	}
}

func TestProofsThatFailACheckAreRefused(t *testing.T) {
	s := newSetup(t)
	token := s.token(t, s.claimsNow(), tokenType, s.k02)
	for name, change := range map[string]func(*http.Request){
		"no proof":       func(r *http.Request) { r.Header.Del(HeaderProof) },
		"two proofs":     func(r *http.Request) { r.Header.Add(HeaderProof, r.Header.Get(HeaderProof)) },
		"another method": func(r *http.Request) { r.Method = http.MethodGet },
		"another path":   func(r *http.Request) { r.URL.Path = "/v1/other" },
		"another host":   func(r *http.Request) { r.Host = "k10.test" },
		"another token": func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+s.token(t, s.claimsNow(), tokenType, s.k02))
		},
		"another scheme": func(r *http.Request) { r.Header.Set("Authorization", "Basic "+token) },
	} {
		request := s.request(t, token)
		change(request)
		if _, err := s.verifier.Verify(request); !errors.Is(err, ErrToken) {
			t.Errorf("%s: got %v, want ErrToken", name, err)
		}
	}
	request := s.request(t, token)
	if _, err := s.verifier.Verify(request); err != nil {
		t.Fatal(err)
	}
	if _, err := s.verifier.Verify(request); !errors.Is(err, ErrToken) {
		t.Errorf("a repeated request is accepted: %v", err)
	}
	s.verifier.Clock = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if _, err := s.verifier.Verify(s.request(t, token)); !errors.Is(err, ErrToken) {
		t.Errorf("an old proof is accepted: %v", err)
	}
}

func TestEverythingATokenNamesCanBeRevoked(t *testing.T) {
	s := newSetup(t)
	claims := s.claimsNow()
	claims.Actor = &Actor{Subject: agent, Runtime: wire.NewID()}
	claims.Delegation, claims.Autonomy = wire.NewID(), "supervised"
	claims.Step = &Step{Plan: wire.NewID(), Number: 1, Attempt: 1}
	claims.Expires = claims.IssuedAt + 30
	token := s.token(t, claims, tokenType, s.k02)
	ago := func(seconds int64) time.Time { return time.Unix(claims.IssuedAt-seconds, 0) }
	for name, each := range map[string]struct {
		kind, id string
		cutoff   time.Time
		refused  bool
	}{
		"person after the sign-in":    {"principal", person, ago(300), true},
		"person before the sign-in":   {"principal", person, ago(700), false},
		"agent after the issue":       {"agent", agent, ago(-1), true},
		"agent before the issue":      {"agent", agent, ago(1), false},
		"runtime":                     {"runtime", string(claims.Actor.Runtime), ago(-1), true},
		"delegation":                  {"delegation", string(claims.Delegation), ago(-1), true},
		"area":                        {"area", "sales", ago(-1), true},
		"task plan":                   {"task_plan", string(claims.Step.Plan), ago(-1), true},
		"something the token has not": {"delegation", string(wire.NewID()), ago(-1), false},
	} {
		s.verifier.Cutoffs = cutoffs{list: map[string]time.Time{each.kind + "/" + each.id: each.cutoff}}
		_, err := s.verifier.Verify(s.request(t, token))
		if errors.Is(err, ErrToken) != each.refused || errors.Is(err, ErrRevoked) != each.refused {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestATokenCanComeWithoutARequest(t *testing.T) {
	s := newSetup(t)
	text := s.token(t, s.claimsNow(), tokenType, s.k02)
	token, err := s.verifier.VerifyText(t.Context(), text)
	if err != nil || token.Subject != person || token.Signed() != text {
		t.Fatalf("token %+v, %v", token, err)
	}
	s.verifier.Cutoffs = cutoffs{list: map[string]time.Time{"principal/" + person: time.Now()}}
	if token, err := s.verifier.VerifyText(t.Context(), text); !errors.Is(err, ErrRevoked) || token == nil {
		t.Errorf("a revoked token gives %v, %v", token, err)
	}
	s.verifier.Audience = "k10"
	if _, err := s.verifier.VerifyText(t.Context(), text); !errors.Is(err, ErrToken) || errors.Is(err, ErrRevoked) {
		t.Errorf("a token for another component gives %v", err)
	}
}

func TestWithoutKeysOrListsNothingIsDecided(t *testing.T) {
	s := newSetup(t)
	token := s.token(t, s.claimsNow(), tokenType, s.k02)
	s.verifier.Cutoffs = cutoffs{err: errors.New("list is an hour old")}
	if _, err := s.verifier.Verify(s.request(t, token)); !errors.Is(err, ErrUnverifiable) {
		t.Errorf("got %v without a cut-off list, want ErrUnverifiable", err)
	}
	s.verifier.Keys = func(context.Context, func(jose.KeySet) error) error {
		return fmt.Errorf("K18 is down: %w", jose.ErrNoKeys)
	}
	if _, err := s.verifier.Verify(s.request(t, token)); !errors.Is(err, ErrUnverifiable) || errors.Is(err, ErrToken) {
		t.Errorf("got %v without keys, want ErrUnverifiable", err)
	}
}

// After an emergency rotation K02 signs at once with a key that the verifier does not have yet.
func TestATokenByANewKeyIsNoWrongToken(t *testing.T) {
	s := newSetup(t)
	next := namedSigner(t, "k02.access-token/main@2")
	newer, err := jose.NewKeySet(next.Public())
	if err != nil {
		t.Fatal(err)
	}
	before, token := s.verifier.Keys, s.token(t, s.claimsNow(), tokenType, next)
	if _, err := s.verifier.Verify(s.request(t, token)); !errors.Is(err, ErrToken) {
		t.Errorf("a key that nobody has gives %v, want ErrToken", err)
	}
	s.verifier.Keys = func(ctx context.Context, check func(jose.KeySet) error) error {
		if err := before(ctx, check); !errors.Is(err, jose.ErrUnknownKey) {
			return err
		}
		return check(newer)
	}
	if _, err := s.verifier.Verify(s.request(t, token)); err != nil {
		t.Errorf("a token by the new key: %v", err)
	}
	old := s.token(t, s.claimsNow(), tokenType, s.k02)
	s.verifier.Keys = newer.Check
	if _, err := s.verifier.Verify(s.request(t, old)); !errors.Is(err, ErrToken) || errors.Is(err, jose.ErrUnknownKey) {
		t.Errorf("a token by the locked key gives %v, want ErrToken and no other look", err)
	}
}

func TestTheKeyOfAProofIsTheOneThatSignedIt(t *testing.T) {
	s := newSetup(t)
	request := httptest.NewRequest(http.MethodPost, "https://k02.test/v1/token", nil)
	if err := Prove(t.Context(), request, s.caller); err != nil {
		t.Fatal(err)
	}
	var proofs Proofs
	key, err := proofs.Key(request, time.Now())
	if err != nil || key.Thumbprint() != s.caller.Public().Thumbprint() {
		t.Fatalf("key %s, %v", key.Thumbprint(), err)
	}
	if _, err := proofs.Key(request, time.Now()); !errors.Is(err, ErrToken) {
		t.Errorf("a repeated proof is accepted: %v", err)
	}
	withToken := s.request(t, s.token(t, s.claimsNow(), tokenType, s.k02))
	if _, err := proofs.Key(withToken, time.Now()); !errors.Is(err, ErrToken) {
		t.Errorf("a proof for a token is accepted as one without: %v", err)
	}
}

// namedSigner returns a new key with the name a key of K18 has.
func namedSigner(t *testing.T, keyID string) *jose.LocalSigner {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewLocalSigner(keyID, private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}
