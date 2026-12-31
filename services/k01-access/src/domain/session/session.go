// Package session keeps people signed in to the web application (K01 LLD part 4, 3). A random value in
// the browser stands for a session, and nothing else about the person leaves K01.
package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// The reasons for which a request over a session does not go on.
var (
	// ErrOver means that there is no such session, or that it has ended.
	ErrOver = errors.New("the session is over")
	// ErrGoesOn means that the time of a session is not over.
	ErrGoesOn = errors.New("the session goes on")
	// ErrAway means that nobody can say now whether the session goes on: K02, or what K01 needs to ask it, cannot
	// be reached or cannot answer.
	ErrAway = errors.New("no answer about the session")
	// ErrForeignArea means that the person does not belong to the area they have chosen.
	ErrForeignArea = errors.New("not an area of the person")
)

// Client is what K02 and the evidence chain call the web application.
const Client wire.Pseudonym = "s-k01"

// Session is the time from a sign-in to a sign-out, or until nobody uses the application any more.
type Session struct {
	// ID is what K02 calls the session.
	ID     wire.ID
	Person wire.Pseudonym
	// Areas are all areas of the person in alphabetical order; they work in one of them at a time.
	Areas []wire.Area
	Area  wire.Area
	// Connection is the one to the IDM that the sign-in named. It is empty if it named none, and in sessions of
	// a version that did not keep it.
	Connection string
	// SignedIn is when the person has proved at the IDM who they are.
	SignedIn time.Time
	// Used is when K01 asked for the last token that K02 has given, Ends when the session ends in any case.
	Used, Ends time.Time
	// Idle is how long the session waits for the next token.
	Idle time.Duration
	// Now is when the store has read this, by the clock to which Used belongs.
	Now time.Time
	// Run is that of the sign-in.
	Run wire.ID
}

// UnusedUntil returns when the session ends if nobody uses it before. Only a token of K02 is a use.
func (s *Session) UnusedUntil() time.Time {
	if idle := s.Used.Add(s.Idle); idle.Before(s.Ends) {
		return idle
	}
	return s.Ends
}

// Store keeps sessions by the values that open them.
type Store interface {
	// Add keeps a session with the id_token of K02. Whoever has this can go on with the session there.
	Add(ctx context.Context, value string, begun *Session, identity string) error
	// Find returns a session, or nil when there is none with this value or its time is over. It changes
	// nothing: the session lives no longer because of it.
	Find(ctx context.Context, value string) (*Session, error)
	// Renew notes when K01 asked for the token that K02 has given, and how long the session waits there for
	// the next one. It returns ErrOver when somebody has ended the session meanwhile.
	Renew(ctx context.Context, value string, asked time.Time, idle time.Duration) error
	// Identity returns the id_token of a session, for a new access token.
	Identity(ctx context.Context, value string) (string, error)
	Move(ctx context.Context, value string, area wire.Area) error
	// Remove takes back a session that nobody has used, without a word to anybody.
	Remove(ctx context.Context, value string) error
	// End ends a session, if it is still there. The evidence chain and K02 learn from it what they do not
	// know yet, even if they do not answer at the moment.
	End(ctx context.Context, id wire.ID, how End) error
	// Close ends the session with a value whose time is over, if it is still there. Without that, a token
	// for which K01 has asked before could bring it back.
	Close(ctx context.Context, value string) error
	// CloseIfOver does the same only if the time of the session is over at that moment, and reports whether
	// the session goes on instead. A token that comes at the same time counts either before it or not at all.
	CloseIfOver(ctx context.Context, value string) (goesOn bool, err error)
	// Expire ends all sessions whose time is over.
	Expire(ctx context.Context) error
}

// Renewal is what K02 gives when a session goes on.
type Renewal struct {
	Token *callctx.Token
	// Idle is how long the session waits there for the next token.
	Idle time.Duration
}

// Provider is K02, which gives access tokens for a session as long as it goes on there.
type Provider interface {
	// Renew returns a new access token for K01 in an area, ErrOver when K02 gives none any more, or ErrAway.
	Renew(ctx context.Context, identity string, area wire.Area) (*Renewal, error)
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
	log      *slog.Logger
	tokens   *tokens
}

// New returns the service.
func New(store Store, provider Provider, journal Journal, log *slog.Logger) *Service {
	return &Service{
		store: store, provider: provider, journal: journal, log: log,
		tokens: &tokens{held: map[wire.ID]*slot{}},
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

// Look returns the session that a value opens, or ErrOver. It needs nobody but K01, and is no use of it.
func (s *Service) Look(ctx context.Context, value string) (*Session, error) {
	found, err := s.store.Find(ctx, value)
	if err == nil && found == nil {
		err = ErrOver
	}
	return found, err
}

// GoOn lets the session wait for the whole time again because the person wants to go on, or returns ErrOver.
// K02 has to give a new token for that. If it does not answer, the session ends when it would have.
func (s *Service) GoOn(ctx context.Context, value string) (*Session, error) {
	found, err := s.Look(ctx, value)
	if err != nil {
		return nil, err
	}
	if err := s.renew(ctx, value, found); err != nil {
		return nil, err
	}
	return s.Look(ctx, value)
}

// Open returns an access token of the person whose session a value opens, or ErrOver.
func (s *Service) Open(ctx context.Context, value string) (*callctx.Token, error) {
	found, err := s.Look(ctx, value)
	if err != nil {
		return nil, err
	}
	return s.token(ctx, value, found)
}

// ChooseArea lets the person go on in another one of their areas, or returns ErrForeignArea or ErrOver. It
// needs a token for that area and none for the one in which they are. If K02 does not answer they stay where
// they are, but if it refuses the token the session is over: the areas of the person may have changed since
// they have signed in. The area must be open before K02 is asked, and still when the person gets there.
func (s *Service) ChooseArea(
	ctx context.Context, value string, area wire.Area, isOpen func() error,
) (*Session, error) {
	found, err := s.Look(ctx, value)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(found.Areas, area) {
		return nil, ErrForeignArea
	}
	if err := isOpen(); err != nil {
		return nil, err
	}
	found.Area = area
	if _, err := s.token(ctx, value, found); err != nil {
		return nil, err
	}
	if err := isOpen(); err != nil {
		return nil, err
	}
	if err := s.store.Move(ctx, value, area); err != nil {
		return nil, err
	}
	return s.Look(ctx, value)
}
