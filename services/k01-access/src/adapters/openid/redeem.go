// The end of a sign-in: what K01 gets for a code (K02 LLD part 4, 4).

package openid

import (
	"context"
	"crypto/mldsa"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

//go:embed generated/k02.id-token.v1.json
var identityText []byte

// identityClaims is the contract of the id_token.
var identityClaims = contract.MustLoad(identityText)

// identity is an id_token of K02.
type identity struct {
	Issuer   string         `json:"iss"`
	Person   wire.Pseudonym `json:"sub"`
	Audience string         `json:"aud"`
	Session  wire.ID        `json:"sid"`
	Nonce    string         `json:"nonce"`
	Areas    []wire.Area    `json:"areas"`
	SignedIn int64          `json:"auth_time"`
	Expires  int64          `json:"exp"`
}

// Redeem implements signin.Provider.
func (p *Provider) Redeem(ctx context.Context, code string, proof signin.Proof) (*signin.Arrival, error) {
	key, err := keyOf(proof.Seed)
	if err != nil {
		return nil, err
	}
	var given struct {
		Access   string `json:"access_token"`
		Identity string `json:"id_token"`
	}
	err = p.endpoint.Ask(ctx, key, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {self}, "redirect_uri": {p.address + back},
		"code": {code}, "code_verifier": {proof.Verifier},
	}, &given)
	if tokens.Refusal(err) == "invalid_grant" {
		return nil, fmt.Errorf("k02 does not take the code: %w", signin.ErrStale)
	}
	if err != nil {
		return nil, p.refused(err)
	}
	arrival, err := p.receive(ctx, given.Identity, given.Access, proof.Nonce)
	switch {
	case errors.Is(err, callctx.ErrRevoked):
		return nil, fmt.Errorf("%w: %w", signin.ErrRefused, err)
	case errors.Is(err, callctx.ErrUnverifiable):
		return nil, p.catalogue.New("halted.provider", problem.WithCause(err))
	case err != nil:
		return nil, p.catalogue.New("internal.bad_response", problem.WithCause(err))
	}
	return arrival, nil
}

// receive checks both tokens that come for a code.
func (p *Provider) receive(ctx context.Context, idToken, access, nonce string) (*signin.Arrival, error) {
	token, err := p.verifier.VerifyText(ctx, access)
	if err != nil {
		return nil, fmt.Errorf("access token: %w", err)
	}
	who, err := p.identify(ctx, idToken, nonce)
	if err != nil {
		return nil, fmt.Errorf("id_token: %w", err)
	}
	if token.Subject != who.Person {
		return nil, errors.New("the two tokens belong to different people")
	}
	return &signin.Arrival{Token: token, Session: &session.Session{
		ID: who.Session, Person: who.Person, Areas: slices.Sorted(slices.Values(who.Areas)), Area: token.Area,
		SignedIn: time.Unix(who.SignedIn, 0), Ends: time.Unix(who.Expires, 0), Identity: idToken,
	}}, nil
}

// identify checks an id_token (OpenID Connect Core 1.0, 3.1.3.7).
func (p *Provider) identify(ctx context.Context, text, nonce string) (*identity, error) {
	keys, err := p.verifier.Keys(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", callctx.ErrUnverifiable, err)
	}
	message, err := jose.VerifyCompact(text, jose.Expectation{
		Type: "JWT", Algorithms: []jose.Algorithm{jose.MLDSA65}, Key: jose.KeysOf(keys, ""),
	})
	if err != nil {
		return nil, err
	}
	if err := identityClaims.CheckDocument(message.Payload); err != nil {
		return nil, err
	}
	var who identity
	if err := json.Unmarshal(message.Payload, &who); err != nil {
		return nil, err
	}
	switch {
	case who.Issuer != p.address || who.Audience != self:
		return nil, fmt.Errorf("issuer %q, audience %q", who.Issuer, who.Audience)
	case who.Nonce != nonce:
		return nil, errors.New("it is for another sign-in")
	case !time.Now().Before(time.Unix(who.Expires, 0)):
		return nil, errors.New("it has expired")
	}
	return &who, nil
}

// keyOf returns the key of an attempt.
func keyOf(seed []byte) (*jose.LocalSigner, error) {
	private, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
	if err != nil {
		return nil, fmt.Errorf("key of a sign-in: %w", err)
	}
	return jose.NewLocalSigner("", private)
}
