// Package signin lets people sign in to the web application over K02 (K01 LLD part 4, 2). The browser
// comes twice: to begin, and with the answer of K02. What K01 has to remember in between is an attempt,
// which nobody else gets to know.
package signin

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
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
	// Former is the session that the new one replaces, if the browser had one. It is noted at the begin,
	// because the browser shows no session when it comes from K02.
	Former *Former `json:"former,omitzero"`
}

// Former is what a sign-in has to know about the session before it.
type Former struct {
	Session wire.ID   `json:"session"`
	Area    wire.Area `json:"area"`
}

// Arrival is somebody who has signed in.
type Arrival struct {
	Session *session.Session
	// Identity is the id_token of K02, Token the first access token of the person for K01.
	Identity string
	Token    *callctx.Token
}

// The reasons for which a sign-in ends without a session.
var (
	// ErrStale means that the browser brings nothing with which one of its sign-ins can go on.
	ErrStale = errors.New("no sign-in of this browser goes on with this")
	// ErrRefused means that K02 does not let the person in. The evidence entry of K02 has the reason.
	ErrRefused = errors.New("k02 does not let the person in")
	// ErrAway means that K02 or the IDM cannot sign anybody in at the moment.
	ErrAway = errors.New("k02 cannot sign anybody in")
	// ErrHalted means that a halt has stopped K02.
	ErrHalted = errors.New("a halt has stopped k02")
	// ErrUnusable means that K02 cannot use the answer of the IDM. An administrator has to look at the connection.
	ErrUnusable = errors.New("k02 cannot use the answer of the idm")
)

// Provider is K02, over which people sign in.
type Provider interface {
	// Begin announces a sign-in to K02 and returns where the browser goes, and the proof for the code
	// with which it comes back.
	Begin(ctx context.Context, wish Wish, state string) (address string, proof Proof, err error)
	// Redeem returns who has signed in, or ErrStale for a code that is not good, or not good any more.
	Redeem(ctx context.Context, code string, proof Proof) (*Arrival, error)
}

// Attempts remembers attempts until the browser comes back.
type Attempts interface {
	// Put keeps an attempt for AttemptLife. The state comes back from K02, the other value from the
	// cookie of the browser; only both together lead to the attempt.
	Put(ctx context.Context, state, browser string, attempt Attempt) error
	// Take returns an attempt and forgets it, or returns nil when there is none.
	Take(ctx context.Context, state, browser string) (*Attempt, error)
}

// Service signs people in.
type Service struct {
	issuer   string
	provider Provider
	attempts Attempts
	sessions *session.Service
}

// New returns the service. The issuer is the address of K02 that browsers bring back.
func New(issuer string, provider Provider, attempts Attempts, sessions *session.Service) *Service {
	return &Service{issuer: issuer, provider: provider, attempts: attempts, sessions: sessions}
}

// Begin begins a sign-in for a browser and returns where it goes next. The browser shows the value of the
// session that it has, if any. The run of the call in the context becomes the run of the sign-in.
func (s *Service) Begin(ctx context.Context, wish Wish, browser, opened string) (string, error) {
	former, err := s.former(ctx, opened)
	if err != nil {
		return "", err
	}
	return s.begin(ctx, wish, browser, former)
}

// former returns the session that a value opens, or nil.
func (s *Service) former(ctx context.Context, opened string) (*Former, error) {
	if opened == "" {
		return nil, nil
	}
	found, err := s.sessions.Look(ctx, opened)
	if errors.Is(err, session.ErrOver) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &Former{Session: found.ID, Area: found.Area}, nil
}

// begin announces a sign-in to K02 and remembers it.
func (s *Service) begin(ctx context.Context, wish Wish, browser string, former *Former) (string, error) {
	call, _ := callctx.From(ctx)
	ctx, cancel := within(ctx, call.Run, nil)
	defer cancel()
	state := rand.Text()
	address, proof, err := s.provider.Begin(ctx, wish, state)
	if err != nil {
		return "", err
	}
	attempt := Attempt{Wish: wish, Proof: proof, Run: call.Run, Former: former}
	if err := s.attempts.Put(ctx, state, browser, attempt); err != nil {
		return "", err
	}
	return address, nil
}

// within returns the context for calls that belong to a sign-in. They have a token only when it is clear
// who signs in.
func within(ctx context.Context, run wire.ID, token *callctx.Token) (context.Context, context.CancelFunc) {
	call, _ := callctx.From(ctx)
	call.Purpose, call.Run, call.Token = purpose, run, token
	return callctx.With(ctx, call)
}
