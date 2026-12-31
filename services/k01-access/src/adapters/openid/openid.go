// Package openid uses K02 as the OpenID provider of K01 (K01 LLD part 4, 2 and 3; K02 LLD part 4, 3 and 4).
package openid

import (
	"context"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

const (
	// self is the name of this unit among the clients of K02.
	self = "s-k01"
	// back is the path to which K02 sends browsers. The configuration of K02 has the whole address.
	back = "/signed-in"

	formType = "application/x-www-form-urlencoded"
)

// Provider is K02. It implements signin.Provider and session.Provider.
type Provider struct {
	endpoint  tokens.Endpoint
	verifier  *callctx.Verifier
	catalogue *problem.Catalogue
	// address is the one that browsers know, which is that of K01 and of K02 at the same time.
	address string
	// key is that of this instance. The tokens of all sessions are bound to it, and it is only in memory.
	key *jose.LocalSigner
}

// New returns the provider. The verifier is that for the access tokens of the unit.
func New(
	endpoint tokens.Endpoint, verifier *callctx.Verifier, catalogue *problem.Catalogue,
) (*Provider, error) {
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		return nil, fmt.Errorf("key for the tokens of sessions: %w", err)
	}
	return &Provider{
		endpoint: endpoint, verifier: verifier, catalogue: catalogue, address: verifier.Issuer, key: key,
	}, nil
}

// Begin implements signin.Provider.
func (p *Provider) Begin(ctx context.Context, wish signin.Wish, state string) (string, signin.Proof, error) {
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return "", signin.Proof{}, fmt.Errorf("key of a sign-in: %w", err)
	}
	proof := signin.Proof{Nonce: rand.Text(), Verifier: rand.Text() + rand.Text(), Seed: private.Bytes()}
	key, err := keyOf(proof.Seed)
	if err != nil {
		return "", signin.Proof{}, err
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
	_, err = p.endpoint.Calls.Call(ctx, "pushAuthorization",
		client.Input{Raw: []byte(form.Encode()), MediaType: formType}, &pushed)
	if err != nil {
		return "", signin.Proof{}, p.notBegun(err, wish.Connection)
	}
	query := url.Values{"client_id": {self}, "request_uri": {pushed.Request}}
	return p.address + "/v1/authorize?" + query.Encode(), proof, nil
}

// notBegun returns the problem of a sign-in that K02 does not begin. If the address names a connection that
// K02 does not have, trying again does not help the person, but another link does. K02 calls such a request
// invalid and says no more. It does the same for a redirect address that it does not know; then every other
// sign-in fails as well, and the log of K02 has the reason.
func (p *Provider) notBegun(err error, connection string) error {
	if connection == "" || tokens.Refusal(err) != "invalid_request" {
		return p.refused(err)
	}
	return p.catalogue.New("invalid.connection",
		problem.WithCause(fmt.Errorf("k02 refuses a sign-in of %s over the connection %q", self, connection)))
}

// refused returns the problem of a request that K02 does not carry out. If K02 refuses it, the two
// configurations do not fit, and the log says what K02 has against it. The person can only try later, and
// no stranger can fill the evidence chain with it.
func (p *Provider) refused(err error) error {
	reason := tokens.Refusal(err)
	if reason == "" {
		return p.tooLate(err)
	}
	return p.catalogue.New("unavailable.provider",
		problem.WithCause(fmt.Errorf("k02 refuses a request of %s: %s", self, reason)))
}

// tooLate gives the silence of K02 one code. K02 knows how long K01 waits for it, so either of them can be the
// first to notice that the time is over. For K01 both mean that K02 has not answered. The deadline as a reason
// would say that the run of K01 had no time left, and the administrator would look for a slow step in it.
func (p *Provider) tooLate(err error) error {
	received, answered := client.Received(err)
	own, isProblem := problem.As(err)
	if !answered || !isProblem || !received.HasReason("unavailable.deadline") {
		return err
	}
	silence := p.catalogue.New("halted.provider", problem.WithProvider("k02"), problem.WithCause(err))
	silence.Origin, silence.Hops = own.Origin, own.Hops
	return silence
}
