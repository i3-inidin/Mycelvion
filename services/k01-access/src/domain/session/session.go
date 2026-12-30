// Package session keeps people signed in to the web application (K01 LLD part 4, 3). A random value in
// the browser stands for a session, and nothing else about the person leaves K01.
package session

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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
	// Ends is when the session ends in any case.
	Ends time.Time
	// Identity is the id_token of K02. Whoever has it can go on with the session there.
	Identity string
	// Run is that of the sign-in.
	Run wire.ID
}

// Store keeps sessions by the values that open them.
type Store interface {
	Add(ctx context.Context, value string, begun *Session) error
	Remove(ctx context.Context, value string) error
}

// Journal writes what happens to a session into the evidence chain, in the name of the person whose
// token the call in the context has.
type Journal interface {
	Started(ctx context.Context, begun *Session) error
}

// Service has the sessions of the web application.
type Service struct {
	store   Store
	journal Journal
}

// New returns the service.
func New(store Store, journal Journal) *Service {
	return &Service{store: store, journal: journal}
}

// Start begins a session and returns the value that opens it. Nobody learns the value before the
// evidence chain has the begin, so a session without evidence is one that nobody can use.
func (s *Service) Start(ctx context.Context, begun *Session) (string, error) {
	random := make([]byte, 32)
	_, _ = rand.Read(random) // never fails (crypto/rand)
	value := base64.RawURLEncoding.EncodeToString(random)
	if err := s.store.Add(ctx, value, begun); err != nil {
		return "", err
	}
	if err := s.journal.Started(ctx, begun); err != nil {
		return "", errors.Join(err, s.store.Remove(ctx, value))
	}
	return value, nil
}
