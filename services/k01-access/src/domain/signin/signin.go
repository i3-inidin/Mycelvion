// Package signin lets people sign in to the web application over K02 (K01 LLD part 4, 2). The browser
// comes twice: to begin, and with the answer of K02. What K01 has to remember in between is an attempt,
// which nobody else gets to know.
package signin

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// AttemptLife is how long somebody may take to sign in.
const AttemptLife = 10 * time.Minute

// purpose is that of every call to another component for a sign-in.
const purpose = "system.sign-in"

// Wish is how somebody wants to sign in.
type Wish struct {
	// Page is what the browser opens afterwards, a path on this host.
	Page string `json:"page"`
	// Connection names the way to the IDM, if there are several; empty means the first one.
	Connection string `json:"connection,omitzero"`
	// Fresh asks the person to prove at the IDM who they are, even if it still knows them.
	Fresh bool `json:"fresh,omitzero"`
}

// Proof is what K01 shows K02 together with a code. Without it, a code is worth nothing.
type Proof struct {
	// Nonce comes back in the id_token, which is good only for this attempt then.
	Nonce string `json:"nonce"`
	// Verifier is the value behind the challenge that K02 has got (RFC 7636).
	Verifier string `json:"verifier"`
	// Seed makes the private key to which the code is bound (RFC 9449).
	Seed []byte `json:"seed"`
}

// Attempt is a sign-in that has begun.
type Attempt struct {
	Wish  Wish  `json:"wish"`
	Proof Proof `json:"proof"`
	// Run is that of the whole sign-in, whatever the runs of the two requests are.
	Run wire.ID `json:"run"`
}

// Provider is K02, over which people sign in.
type Provider interface {
	// Begin announces a sign-in to K02 and returns where the browser goes, and the proof for the code
	// with which it comes back.
	Begin(ctx context.Context, wish Wish, state string) (address string, proof Proof, err error)
}

// Attempts remembers attempts until the browser comes back.
type Attempts interface {
	// Put keeps an attempt for AttemptLife. The state comes back from K02, the other value from the
	// cookie of the browser; only both together lead to the attempt.
	Put(ctx context.Context, state, browser string, attempt Attempt) error
}

// Service signs people in.
type Service struct {
	provider Provider
	attempts Attempts
}

// New returns the service.
func New(provider Provider, attempts Attempts) *Service {
	return &Service{provider: provider, attempts: attempts}
}

// Begin begins a sign-in for a browser and returns where it goes next. The run of the call in the
// context becomes the run of the sign-in.
func (s *Service) Begin(ctx context.Context, wish Wish, browser string) (string, error) {
	call, _ := callctx.From(ctx)
	call.Purpose = purpose
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	state := rand.Text()
	address, proof, err := s.provider.Begin(ctx, wish, state)
	if err != nil {
		return "", err
	}
	if err := s.attempts.Put(ctx, state, browser, Attempt{Wish: wish, Proof: proof, Run: call.Run}); err != nil {
		return "", err
	}
	return address, nil
}
