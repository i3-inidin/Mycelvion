// Package session keeps people signed in to the web application (K01 LLD part 4, 3). A random value in
// the browser stands for a session, and nothing else about the person leaves K01.
package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// IdleLife is how long a session waits for the next request.
const IdleLife = 30 * time.Minute

// The reasons for which a request over a session does not go on.
var (
	// ErrOver means that there is no such session, or that it has ended.
	ErrOver = errors.New("the session is over")
	// ErrForeignArea means that the person does not belong to the area they have chosen.
	ErrForeignArea = errors.New("not an area of the person")
)

// Session is the time from a sign-in to a sign-out, or until nobody uses the application any more.
type Session struct {
	// ID is what K02 calls the session.
	ID     wire.ID
	Person wire.Pseudonym
	// Areas are all areas of the person in alphabetical order; they work in one of them at a time.
	Areas []wire.Area
	Area  wire.Area
	// SignedIn is when the person has proved at the IDM who they are.
	SignedIn time.Time
	// Used is the time of the last request, Ends when the session ends in any case.
	Used, Ends time.Time
	// Run is that of the sign-in.
	Run wire.ID
}

// UnusedUntil returns when the session ends if nobody uses it before.
func (s *Session) UnusedUntil() time.Time {
	if idle := s.Used.Add(IdleLife); idle.Before(s.Ends) {
		return idle
	}
	return s.Ends
}

// Store keeps sessions by the values that open them.
type Store interface {
	// Add keeps a session with the id_token of K02. Whoever has this can go on with the session there.
	Add(ctx context.Context, value string, begun *Session, identity string) error
	// Use returns a session and notes that somebody uses it. It returns nil when there is none with this
	// value, or when it has ended by itself.
	Use(ctx context.Context, value string) (*Session, error)
	// Identity returns the id_token of a session, for a new access token.
	Identity(ctx context.Context, value string) (string, error)
	Move(ctx context.Context, value string, area wire.Area) error
	// Remove takes back a session that nobody has used, without a word to anybody.
	Remove(ctx context.Context, value string) error
	// End ends a session, if it is still there. The evidence chain and K02 learn from it what they do not
	// know yet, even if they do not answer at the moment.
	End(ctx context.Context, id wire.ID, how End) error
	// Expire ends all sessions whose time is over.
	Expire(ctx context.Context) error
}

// Provider is K02, which gives access tokens for a session as long as it goes on there.
type Provider interface {
	// Renew returns a new access token for K01 in an area, or ErrOver when K02 gives none any more.
	Renew(ctx context.Context, identity string, area wire.Area) (*callctx.Token, error)
	// Good reports whether a token is still good. An error means that nobody can say.
	Good(ctx context.Context, token *callctx.Token) (bool, error)
}

// Journal writes what happens to a session into the evidence chain, in the name of the person whose
// token the call in the context has.
type Journal interface {
	Started(ctx context.Context, begun *Session) error
}

// Service has the sessions of the web application.
type Service struct {
	store    Store
	provider Provider
	journal  Journal
	tokens   *tokens
}

// New returns the service.
func New(store Store, provider Provider, journal Journal) *Service {
	return &Service{
		store: store, provider: provider, journal: journal, tokens: &tokens{held: map[wire.ID]*slot{}},
	}
}

// Start begins a session with the id_token of K02 and returns the value that opens it. Nobody learns the
// value before the evidence chain has the begin, so a session without evidence is one that nobody can use.
func (s *Service) Start(ctx context.Context, begun *Session, identity string) (string, error) {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // never fails (crypto/rand)
	value := base64.RawURLEncoding.EncodeToString(random)
	if err := s.store.Add(ctx, value, begun, identity); err != nil {
		return "", err
	}
	if err := s.journal.Started(ctx, begun); err != nil {
		return "", errors.Join(err, s.store.Remove(ctx, value))
	}
	return value, nil
}

// Look returns the session that a value opens, or ErrOver. It needs nobody but K01.
func (s *Service) Look(ctx context.Context, value string) (*Session, error) {
	found, err := s.store.Use(ctx, value)
	if err == nil && found == nil {
		err = ErrOver
	}
	return found, err
}

// Open returns an access token of the person whose session a value opens, or ErrOver. When K02 gives none
// any more, the session is over here too.
func (s *Service) Open(ctx context.Context, value string) (*callctx.Token, error) {
	found, err := s.Look(ctx, value)
	if err != nil {
		return nil, err
	}
	token, err := s.token(ctx, value, found)
	if errors.Is(err, ErrOver) {
		return nil, errors.Join(err, s.End(ctx, found.ID, Expired))
	}
	return token, err
}

// ChooseArea lets the person go on in another one of their areas.
func (s *Service) ChooseArea(ctx context.Context, value string, area wire.Area) (*Session, error) {
	found, err := s.Look(ctx, value)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(found.Areas, area) {
		return nil, ErrForeignArea
	}
	if err := s.store.Move(ctx, value, area); err != nil {
		return nil, err
	}
	found.Area = area
	return found, nil
}
