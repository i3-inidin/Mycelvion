// Stand-in for K02: it issues real tokens for people and agents that the test invents, exchanges
// them, and knows what the test has revoked.

package trusttest

import (
	"context"
	"crypto/mldsa"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	keySetType = "application/jwk-set+json"
	tokenLife  = 5 * time.Minute
	// stepLife is the longest life K02 gives a token for a step of a task plan.
	stepLife    = 3 * time.Minute
	tokenType   = "at+jwt"
	issuedType  = "urn:ietf:params:oauth:token-type:access_token"
	exchange    = "urn:ietf:params:oauth:grant-type:token-exchange"
	defaultArea = "default"
	unavailable = "temporarily_unavailable" // the failure that stands for a halt
	// defaultScope has the form of every scope: what is allowed, and with what (K02 LLD 2.1).
	defaultScope = "read:knowledge"
	// signing is the purpose for which the real K02 has its key.
	signing = "k02.access-token"
)

// Issuer issues access tokens.
type Issuer struct {
	// Address is where the stand-in listens; it is also the issuer its tokens name.
	Address string

	t         *testing.T
	catalogue *problem.Catalogue
	signer    *jose.LocalSigner
	proofs    callctx.Proofs

	mu      sync.Mutex
	vault   *Vault
	issued  []callctx.Token
	revoked []revocation
	failure string
	// people are those K02 knows, by IDM connection and subject; ended are those without a session.
	people map[subject]wire.Pseudonym
	ended  []wire.Pseudonym
	// groups has the members of each group by its name and area.
	groups map[groupIn][]wire.Pseudonym
	// signIns are the sign-ins under way by the value that goes on with each, sessions what became of
	// them by their id_token.
	visitor  Visitor
	idle     time.Duration
	signIns  map[string]*signIn
	sessions map[string]*signIn
}

// revocation is an entry of the cut-off list.
type revocation struct {
	Kind   string         `json:"kind"`
	ID     string         `json:"id"`
	Before wire.Timestamp `json:"revoked_before"`
}

// startIssuer starts the stand-in with a new key.
func startIssuer(kernel *Kernel) *Issuer {
	kernel.t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		kernel.t.Fatal(err)
	}
	signer, err := jose.NewLocalSigner("k02.access-token/main@1", private)
	if err != nil {
		kernel.t.Fatal(err)
	}
	issuer := &Issuer{
		t: kernel.t, catalogue: servicetest.Catalogue(kernel.t, "k02"), signer: signer,
		revoked: []revocation{}, people: map[subject]wire.Pseudonym{},
		groups: map[groupIn][]wire.Pseudonym{}, signIns: map[string]*signIn{}, sessions: map[string]*signIn{},
	}
	verifier := issuer.Verifier("k02")
	issuer.Address = kernel.Serve("k02", server.Settings{
		Catalogue: issuer.catalogue, Verifier: verifier,
		Provided: []server.Provided{{Contract: tokens.Contract, Handlers: server.Handlers{
			"token": issuer.token, "jwks": issuer.jwks, "listRevocations": issuer.listRevocations,
			"resolvePeople": issuer.resolvePeople, "releaseUserAssertion": issuer.releaseUserAssertion,
			"pushAuthorization": issuer.pushAuthorization, "authorize": issuer.authorize,
			"callback": issuer.callback, "endSession": issuer.endSession,
			"clientKeys": issuer.clientKeys, "listGroupMembers": issuer.listGroupMembers,
		}}},
	})
	// The address is the name of the issuer; nobody calls it before the test knows it.
	verifier.Issuer = issuer.Address
	return issuer
}

// Verifier returns what a component needs to check tokens of this issuer.
func (i *Issuer) Verifier(component string) *callctx.Verifier {
	return &callctx.Verifier{Issuer: i.Address, Audience: component, Keys: i.keys, Cutoffs: i}
}

// trust lets the stand-ins also take the tokens of the real K02, when that is the unit under test: it
// signs with its key in the vault and names the address of the stand-in as the issuer.
func (i *Issuer) trust(vault *Vault) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.vault = vault
}

// Fail lets every request for a token fail with an error of OAuth such as invalid_grant, or with
// temporarily_unavailable for a halt, which stops new sign-ins and whatever else is asked about people;
// an empty text ends that.
func (i *Issuer) Fail(failure string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.failure = failure
}

// Revoke makes everything invalid that names this and was issued before now.
func (i *Issuer) Revoke(kind, id string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.revoked = append(i.revoked, revocation{kind, id, wire.At(time.Now().Add(time.Second))})
}

// Issued returns the tokens given out so far at the token endpoint, in order.
func (i *Issuer) Issued() []callctx.Token {
	i.mu.Lock()
	defer i.mu.Unlock()
	return slices.Clone(i.issued)
}

// RevokedBefore implements callctx.Cutoffs.
func (i *Issuer) RevokedBefore(_ context.Context, kind, id string) (time.Time, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	var latest time.Time
	for _, each := range i.revoked {
		if each.Kind == kind && each.ID == id && each.Before.After(latest) {
			latest = each.Before.Time
		}
	}
	return latest, nil
}

// Session is a signed-in person or a running agent. It implements client.Tokens, so a test can call
// a component as K01 or K06 does.
type Session struct {
	issuer *Issuer
	claims callctx.Token
	key    *jose.LocalSigner
}

// Session starts a session with the claims the test needs; what every token has is added.
func (i *Issuer) Session(claims callctx.Token) *Session {
	i.t.Helper()
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		i.t.Fatal(err)
	}
	if claims.Subject.IsPerson() && claims.AuthTime == 0 {
		claims.AuthTime = time.Now().Add(-time.Minute).Unix()
	}
	return &Session{issuer: i, claims: claims, key: key}
}

// Token implements client.Tokens.
func (s *Session) Token(
	ctx context.Context, call callctx.Call, audience string,
) (string, *jose.LocalSigner, error) {
	text, err := s.issuer.sign(ctx, s.claims, audience, "s-"+call.Caller, s.key.Public())
	return text, s.key, err
}

// sign issues a token for an audience, bound to a key.
func (i *Issuer) sign(
	ctx context.Context, claims callctx.Token, audience, holder string, key jose.PublicKey,
) (string, error) {
	now := time.Now()
	claims.Issuer, claims.Audience, claims.ID = i.Address, audience, wire.NewID()
	claims.IssuedAt, claims.Expires = now.Unix(), now.Add(lifeOf(claims)).Unix()
	claims.Confirmation, claims.Client = callctx.Confirmation{Thumbprint: key.Thumbprint()}, "s-k01"
	if len(holder) > len("s-") {
		claims.Client = wire.Pseudonym(holder)
	}
	if claims.Area == "" {
		claims.Area = defaultArea
	}
	if claims.Scope == "" {
		claims.Scope = defaultScope
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	return jose.SignCompact(ctx, i.signer, jose.Header{Type: tokenType}, payload)
}

// lifeOf returns how long a token with these claims is valid.
func lifeOf(claims callctx.Token) time.Duration {
	if claims.Step != nil {
		return stepLife
	}
	return tokenLife
}

// failing returns the answer to a request for a token while the test lets them fail, or nil.
func (i *Issuer) failing() *server.Answer {
	i.mu.Lock()
	defer i.mu.Unlock()
	switch i.failure {
	case "":
		return nil
	case unavailable:
		return refuse(http.StatusServiceUnavailable, i.failure)
	}
	return refuse(http.StatusBadRequest, i.failure)
}

// token is the token endpoint. It answers errors as K02 does: without the reason.
func (i *Issuer) token(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if refused := i.failing(); refused != nil {
		return refused, nil
	}
	holder, _, _ := strings.Cut(request.Call.Caller, "-")
	form, err := url.ParseQuery(string(request.Body))
	if err != nil || holder == "" {
		return refuse(http.StatusUnauthorized, "invalid_client"), nil
	}
	key, err := i.proofs.Key(request.Original, time.Now())
	if err != nil {
		return refuse(http.StatusBadRequest, "invalid_dpop_proof"), nil
	}
	claims, begun, err := i.grant(form, holder, key)
	if err != nil {
		return refuse(http.StatusBadRequest, "invalid_grant"), nil
	}
	text, err := i.sign(ctx, claims, claims.Audience, "s-"+holder, key)
	if err != nil {
		return nil, err
	}
	i.mu.Lock()
	i.issued = append(i.issued, claims)
	i.mu.Unlock()
	answer := map[string]any{
		"access_token": text, "token_type": "DPoP", "expires_in": int(lifeOf(claims).Seconds()),
		"issued_token_type": issuedType,
	}
	if begun != nil || form.Get("subject_token_type") == identityInput {
		answer["session_idle"] = i.idleSeconds()
	}
	if begun != nil {
		if answer["id_token"], err = i.open(ctx, begun); err != nil {
			return nil, err
		}
	}
	return server.JSON(http.StatusOK, answer), nil
}

// read returns the claims of a token that its audience wants to exchange.
func (i *Issuer) read(text, holder string) (callctx.Token, error) {
	message, err := jose.VerifyCompact(text, jose.Expectation{
		Type: tokenType, Algorithms: []jose.Algorithm{jose.MLDSA65},
		Key: func(jose.Header) (jose.PublicKey, error) { return i.signer.Public(), nil },
	})
	if err != nil {
		return callctx.Token{}, err
	}
	var claims callctx.Token
	if err := json.Unmarshal(message.Payload, &claims); err != nil {
		return callctx.Token{}, err
	}
	if claims.Audience != holder || time.Now().Unix() >= claims.Expires {
		return callctx.Token{}, errors.New("token of another component or expired")
	}
	return claims, nil
}

// refuse returns an error of OAuth. As that of K02, it has the problem as well.
func refuse(status int, reason string) *server.Answer {
	failure := problem.Shared("k02").New("forbidden.denied")
	if status == http.StatusServiceUnavailable {
		failure = problem.Shared("k02").New("halted.evidence", problem.WithProvider("k13"))
	}
	return server.JSON(status, map[string]any{"error": reason, "problem": failure})
}

// keys implements jose.Keys with the own key, and that of the K02 under test as soon as it has one.
func (i *Issuer) keys(_ context.Context, check func(jose.KeySet) error) error {
	i.mu.Lock()
	vault := i.vault
	i.mu.Unlock()
	set, err := jose.NewKeySet(append(vault.public(signing), i.signer.Public())...)
	if err != nil {
		return fmt.Errorf("%w: %w", jose.ErrNoKeys, err)
	}
	return check(set)
}

// jwks publishes the verification keys.
func (i *Issuer) jwks(context.Context, *server.Request) (*server.Answer, error) {
	return keySet(i.signer.Public())
}

// keySet returns an answer with public keys.
func keySet(keys ...jose.PublicKey) (*server.Answer, error) {
	encoded, err := json.Marshal(map[string]any{"keys": keys})
	return &server.Answer{Status: http.StatusOK, Raw: encoded, MediaType: keySetType}, err
}

// listRevocations returns the whole cut-off list.
func (i *Issuer) listRevocations(context.Context, *server.Request) (*server.Answer, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return server.JSON(http.StatusOK, map[string]any{"until": wire.Now(), "entries": slices.Clone(i.revoked)}), nil
}
