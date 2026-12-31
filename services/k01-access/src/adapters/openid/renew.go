// Further access tokens for a session (K02 LLD part 4, 4).

package openid

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// Renew implements session.Provider.
func (p *Provider) Renew(ctx context.Context, identity string, area wire.Area) (*callctx.Token, error) {
	var given struct {
		Access string `json:"access_token"`
	}
	err := p.endpoint.Ask(ctx, p.key, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {p.verifier.Audience},
		"subject_token": {identity}, "subject_token_type": {"urn:ietf:params:oauth:token-type:id_token"},
		"area": {string(area)},
	}, &given)
	if tokens.Refusal(err) == "invalid_grant" {
		return nil, fmt.Errorf("k02 gives no token: %w", session.ErrOver)
	}
	if err != nil {
		return nil, p.refused(err)
	}
	token, err := p.verifier.VerifyText(ctx, given.Access)
	if errors.Is(err, callctx.ErrRevoked) {
		// Nothing that K02 gives for this sign-in is good any more.
		return nil, fmt.Errorf("%w: %w", session.ErrOver, err)
	}
	if err != nil {
		return nil, p.unverified(err)
	}
	return token, nil
}

// Good implements session.Provider.
func (p *Provider) Good(ctx context.Context, token *callctx.Token) (bool, error) {
	_, err := p.verifier.VerifyText(ctx, token.Signed())
	if errors.Is(err, callctx.ErrUnverifiable) {
		return false, p.unverified(err)
	}
	return err == nil, nil
}

// unverified returns the problem of something from K02 that K01 cannot accept.
func (p *Provider) unverified(err error) error {
	if errors.Is(err, callctx.ErrUnverifiable) {
		return p.catalogue.New("halted.provider", problem.WithCause(err))
	}
	return p.catalogue.New("internal.bad_response", problem.WithCause(err))
}
