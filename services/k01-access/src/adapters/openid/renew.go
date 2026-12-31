// Further access tokens for a session (K02 LLD part 4, 4).

package openid

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// The times in seconds for which K02 can wait for the next token of a session (session_idle).
const (
	shortestIdle = 300
	longestIdle  = 1800
)

// Renew implements session.Provider.
func (p *Provider) Renew(ctx context.Context, identity string, area wire.Area) (*session.Renewal, error) {
	var given struct {
		Access string `json:"access_token"`
		Idle   int    `json:"session_idle"`
	}
	asked := time.Now()
	err := p.endpoint.Ask(ctx, p.key, url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:token-exchange"}, "audience": {p.verifier.Audience},
		"subject_token": {identity}, "subject_token_type": {"urn:ietf:params:oauth:token-type:id_token"},
		"area": {string(area)},
	}, &given)
	if tokens.Refusal(err) == "invalid_grant" {
		return nil, fmt.Errorf("k02 gives no token: %w: %w", session.ErrOver, p.denied(err))
	}
	if err != nil {
		return nil, unanswered(p.refused(ctx, asked, err), tokens.Refusal(err))
	}
	token, err := p.verifier.VerifyText(ctx, given.Access)
	if errors.Is(err, callctx.ErrRevoked) {
		// Nothing that K02 gives for this sign-in is good any more.
		return nil, fmt.Errorf("%w: %w", session.ErrOver, err)
	}
	if err != nil {
		return nil, p.unverified(err)
	}
	idle, err := waiting(given.Idle)
	if err != nil {
		return nil, p.unverified(err)
	}
	return &session.Renewal{Token: token, Idle: idle}, nil
}

// unanswered adds session.ErrAway to a failure that says nothing about the session: K02 could not be reached,
// or has given one of the reasons with which it says that it cannot answer now (RFC 6749, 4.1.2.1). With
// every other reason it has answered.
func unanswered(failure error, reason string) error {
	found, isProblem := problem.As(failure)
	isAway := isProblem && (found.Class == problem.Unavailable || found.Class == problem.Halted)
	if reason != "" {
		isAway = reason == "temporarily_unavailable" || reason == "server_error"
	}
	if isAway {
		return fmt.Errorf("%w: %w", session.ErrAway, failure)
	}
	return failure
}

// waiting returns how long K02 waits for the next token of a session, which it says in seconds. K01 has no
// value of its own for that: people would read a wrong end of their session.
func waiting(seconds int) (time.Duration, error) {
	if seconds < shortestIdle || seconds > longestIdle {
		return 0, fmt.Errorf("k02 does not say how long the session waits: session_idle is %d", seconds)
	}
	return time.Duration(seconds) * time.Second, nil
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
