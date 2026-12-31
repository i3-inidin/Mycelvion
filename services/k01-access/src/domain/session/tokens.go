// The access tokens of the sessions that this instance has served lately. They are only in its memory.

package session

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxHeld bounds the tokens in memory. Every one of them can be had again.
const maxHeld = 10_000

// tokens has the last token of each session.
type tokens struct {
	mu   sync.Mutex
	held map[wire.ID]*slot
}

// slot is the place for the token of one session. The requests of one page come at the same time; they
// wait for each other here, so that K02 is asked once and not by each of them.
type slot struct {
	mu    sync.Mutex
	token *callctx.Token
}

// of returns the place for a session.
func (t *tokens) of(session wire.ID) *slot {
	t.mu.Lock()
	defer t.mu.Unlock()
	if found := t.held[session]; found != nil {
		return found
	}
	if len(t.held) >= maxHeld {
		t.clean()
	}
	if len(t.held) >= maxHeld {
		clear(t.held)
	}
	made := &slot{}
	t.held[session] = made
	return made
}

// drop forgets the token of a session.
func (t *tokens) drop(session wire.ID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.held, session)
}

// tidy forgets the tokens that nobody can use any more. Without it, a session that another instance has
// ended would leave the pseudonym of the person here.
func (t *tokens) tidy() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.clean()
}

// clean does the work of tidy. The lock is held.
func (t *tokens) clean() {
	maps.DeleteFunc(t.held, func(_ wire.ID, each *slot) bool { return each.idle() })
}

// idle reports whether nobody has any use for a slot.
func (s *slot) idle() bool {
	if !s.mu.TryLock() {
		return false
	}
	defer s.mu.Unlock()
	return s.token == nil || !fresh(s.token)
}

// fresh reports whether at least half of the life of a token is left. A token for another component ends
// with the one it comes from, so an old one would leave no time for the work.
func fresh(token *callctx.Token) bool {
	half := time.Duration(token.Expires-token.IssuedAt) * time.Second / 2
	return time.Until(time.Unix(token.Expires, 0)) >= half
}

// token returns an access token for the area in which somebody works. It is the one of an earlier request
// as long as that one is fresh and nothing that it names has been revoked.
func (s *Service) token(ctx context.Context, value string, opened *Session) (*callctx.Token, error) {
	place := s.tokens.of(opened.ID)
	place.mu.Lock()
	defer place.mu.Unlock()
	if place.token != nil && place.token.Area == opened.Area && fresh(place.token) {
		good, err := s.provider.Good(ctx, place.token)
		if err != nil {
			return nil, err
		}
		if good {
			return place.token, nil
		}
	}
	identity, err := s.store.Identity(ctx, value)
	if err != nil {
		return nil, err
	}
	place.token, err = s.provider.Renew(ctx, identity, opened.Area)
	return place.token, err
}
