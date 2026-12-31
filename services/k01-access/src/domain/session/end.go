// The end of sessions (K01 LLD part 4, 3).

package session

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// End is how a session has ended.
type End string

const (
	// Ended is the end by the person, who signs out or signs in anew.
	Ended End = "ended"
	// Expired is every other end: by time, or because K02 gives no token any more.
	Expired End = "expired"
)

// SignOut ends the session that a value opens, or returns ErrOver. It needs nobody but K01. After both,
// nothing brings the session back.
func (s *Service) SignOut(ctx context.Context, value string) error {
	found, err := s.Look(ctx, value)
	if errors.Is(err, ErrOver) {
		if failure := s.store.Close(ctx, value); failure != nil {
			return failure
		}
	}
	if err != nil {
		return err
	}
	return s.End(ctx, found.ID, Ended)
}

// SignOutIfOver ends the session only if its time is over, and returns ErrOver then. If the person has gone on
// with it meanwhile it changes nothing and returns ErrGoesOn.
func (s *Service) SignOutIfOver(ctx context.Context, value string) error {
	goesOn, err := s.store.CloseIfOver(ctx, value)
	if err != nil {
		return err
	}
	if goesOn {
		return ErrGoesOn
	}
	return ErrOver
}

// End ends a session. One that has ended already is no error.
func (s *Service) End(ctx context.Context, id wire.ID, how End) error {
	if err := s.store.End(ctx, id, how); err != nil {
		return err
	}
	s.tokens.drop(id)
	return nil
}

// Expire ends all sessions whose time is over. Nobody can use them any more, but they still need their end
// in the evidence chain.
func (s *Service) Expire(ctx context.Context) error {
	s.tokens.tidy()
	return s.store.Expire(ctx)
}
