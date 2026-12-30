// The end of sessions (K01 LLD part 4, 3).

package session

import (
	"context"
	"time"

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

// sweepPause is the time between two looks for sessions whose time is over.
const sweepPause = time.Minute

// SignOut ends the session that a value opens, or returns ErrOver. It needs nobody but K01.
func (s *Service) SignOut(ctx context.Context, value string) error {
	found, err := s.Look(ctx, value)
	if err != nil {
		return err
	}
	return s.End(ctx, found.ID, Ended)
}

// End ends a session. One that has ended already is no error.
func (s *Service) End(ctx context.Context, id wire.ID, how End) error {
	if err := s.store.End(ctx, id, how); err != nil {
		return err
	}
	s.tokens.drop(id)
	return nil
}

// Sweep ends the sessions whose time is over, until the context ends. A failure is reported, and the
// next look comes after the usual time: nobody can use such a session in the meantime.
func (s *Service) Sweep(ctx context.Context, report func(err error)) error {
	for {
		if err := s.store.Expire(ctx); err != nil && ctx.Err() == nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sweepPause):
		}
	}
}
