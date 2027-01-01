// Sessions: what follows from the sign-in of a person at a client until it ends (K02 LLD part 4, 4).

package signin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// ErrOtherClient says that a session belongs to another client than the one that wants to end it.
var ErrOtherClient = errors.New("the session belongs to another client")

// Limits say how long a session lives.
type Limits struct {
	// Life ends every session, Idle one for which nobody needs a token.
	Life, Idle time.Duration
}

// Store keeps the sessions. Its clock is the one that counts.
type Store interface {
	// Start keeps a new session together with its sign-in and the code that has begun it. It returns when
	// the session ends at the latest.
	Start(ctx context.Context, begun tokens.Opened, code string, life time.Duration) (time.Time, error)
	// Use returns a session, or nil when it has ended or was not used within the idle time. It counts
	// as used from now on.
	Use(ctx context.Context, id wire.ID, idle time.Duration) (*tokens.Session, error)
	// End ends a session of a client. It reports whether the session belongs to somebody else, who
	// still has it. One that has ended already is no error.
	End(ctx context.Context, id wire.ID, client wire.Pseudonym) (elsewhere bool, err error)
	// EndOf ends the session that a code has begun, and reports whether there was one.
	EndOf(ctx context.Context, code string) (bool, error)
}

// Sessions begins, finds and ends the sessions of people. It implements tokens.Sessions.
type Sessions struct {
	tickets Tickets
	store   Store
	limits  Limits
}

// NewSessions returns the sessions of an installation. The tickets are those of the provider that
// gives out the codes.
func NewSessions(tickets Tickets, store Store, limits Limits) *Sessions {
	return &Sessions{tickets: tickets, store: store, limits: limits}
}

// Open implements tokens.Sessions. A code is good once, also when what comes with it does not fit.
func (s *Sessions) Open(ctx context.Context, holder tokens.Holder, code tokens.Code) (*tokens.Opened, error) {
	var granted Grant
	found, err := s.tickets.Take(ctx, ForCode, code.Value, &granted)
	switch {
	case err != nil:
		return nil, err
	case !found:
		return nil, s.repeated(ctx, code.Value)
	}
	if other := granted.differs(holder, code); other != "" {
		return nil, fmt.Errorf("%w: the code belongs to another %s", tokens.ErrNoSession, other)
	}
	begun := tokens.Opened{
		Session: tokens.Session{
			ID: wire.NewID(), Person: granted.Person, Client: granted.Client, Scope: granted.Scope,
			SignedIn: granted.SignedIn, Idle: s.limits.Idle,
		},
		Class: granted.Class, Methods: granted.Methods, Nonce: granted.Nonce, Assertion: granted.Assertion,
	}
	if begun.Ends, err = s.store.Start(ctx, begun, code.Value, s.limits.Life); err != nil {
		return nil, err
	}
	return &begun, nil
}

// repeated says why nothing belongs to a code. If it was used before, two have had it, and nobody can
// tell who of them began the session, so the session ends (RFC 6749, 4.1.2).
func (s *Sessions) repeated(ctx context.Context, code string) error {
	ended, err := s.store.EndOf(ctx, code)
	switch {
	case err != nil:
		return err
	case ended:
		return fmt.Errorf("%w: the code came a second time, so its session has ended", tokens.ErrNoSession)
	}
	return fmt.Errorf("%w: the code has expired or never existed", tokens.ErrNoSession)
}

// differs returns what does not fit the request for the sign-in, or nothing.
func (g Grant) differs(holder tokens.Holder, code tokens.Code) string {
	challenge := sha256.Sum256([]byte(code.Verifier))
	switch {
	case g.Client != holder.Pseudonym() || g.Client != code.Client:
		return "client"
	case g.Redirect != code.Redirect:
		return "redirect address"
	case g.Challenge != base64.RawURLEncoding.EncodeToString(challenge[:]):
		return "code verifier"
	case g.Key != holder.Key:
		return "key"
	}
	return ""
}

// Use implements tokens.Sessions.
func (s *Sessions) Use(ctx context.Context, id wire.ID) (*tokens.Session, error) {
	session, err := s.store.Use(ctx, id, s.limits.Idle)
	switch {
	case err != nil:
		return nil, err
	case session == nil:
		return nil, fmt.Errorf("%w: it has ended", tokens.ErrNoSession)
	}
	session.Idle = s.limits.Idle
	return session, nil
}

// End ends a session that has ended at its client: the person has signed out there, or its time is over.
func (s *Sessions) End(ctx context.Context, id wire.ID, client wire.Pseudonym) error {
	elsewhere, err := s.store.End(ctx, id, client)
	if err == nil && elsewhere {
		err = ErrOtherClient
	}
	return err
}
