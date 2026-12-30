// Package openid uses K02 as the OpenID provider of K01 (K01 LLD part 4, 2; K02 LLD part 4, 3).
package openid

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const (
	// self is the name of this unit among the clients of K02.
	self = "s-k01"
	// back is the path to which K02 sends browsers. The configuration of K02 has the whole address.
	back = "/signed-in"

	formType = "application/x-www-form-urlencoded"
)

// Provider is K02. It implements signin.Provider.
type Provider struct {
	calls     *client.Client
	address   string
	catalogue *problem.Catalogue
}

// New returns the provider. The client is one for K02; the address is the one that browsers know, which
// is that of K01 and of K02 at the same time.
func New(calls *client.Client, address string, catalogue *problem.Catalogue) *Provider {
	return &Provider{calls: calls, address: address, catalogue: catalogue}
}

// Begin implements signin.Provider.
func (p *Provider) Begin(ctx context.Context, wish signin.Wish, state string) (string, signin.Proof, error) {
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return "", signin.Proof{}, fmt.Errorf("key of a sign-in: %w", err)
	}
	key, err := jose.NewLocalSigner("", private)
	if err != nil {
		return "", signin.Proof{}, fmt.Errorf("key of a sign-in: %w", err)
	}
	verifier := make([]byte, 32)
	_, _ = rand.Read(verifier) // never fails (crypto/rand)
	proof := signin.Proof{
		Nonce: rand.Text(), Verifier: base64.RawURLEncoding.EncodeToString(verifier), Seed: private.Bytes(),
	}
	challenge := sha256.Sum256([]byte(proof.Verifier))
	form := url.Values{
		"response_type": {"code"}, "client_id": {self}, "redirect_uri": {p.address + back}, "scope": {"openid"},
		"state": {state}, "nonce": {proof.Nonce}, "dpop_jkt": {key.Public().Thumbprint()},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	if wish.Fresh {
		form.Set("prompt", "login")
	}
	if wish.Connection != "" {
		form.Set("idp_hint", wish.Connection)
	}
	var pushed struct {
		Request string `json:"request_uri"`
	}
	_, err = p.calls.Call(ctx, "pushAuthorization",
		client.Input{Raw: []byte(form.Encode()), MediaType: formType}, &pushed)
	if err != nil {
		return "", signin.Proof{}, p.refused(err)
	}
	query := url.Values{"client_id": {self}, "request_uri": {pushed.Request}}
	return p.address + "/v1/authorize?" + query.Encode(), proof, nil
}

// refused returns the problem of a sign-in that K02 does not begin. If K02 refuses the request itself,
// the two configurations do not fit, and the log says what K02 has against it. The person can only try
// later, and no stranger can fill the evidence chain with it.
func (p *Provider) refused(err error) error {
	var answer *client.Declared
	if !errors.As(err, &answer) {
		return err
	}
	var reason struct {
		Code string `json:"error"`
	}
	if json.Unmarshal(answer.Body, &reason) != nil {
		return err
	}
	return p.catalogue.New("unavailable.provider",
		problem.WithCause(fmt.Errorf("k02 does not begin a sign-in of %s: %s", self, reason.Code)))
}
