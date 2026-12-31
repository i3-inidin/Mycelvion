// The access tokens of the sessions that this instance has served lately. They are only in its memory.

package session

import (
	"context"
	"errors"
	"maps"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// maxHeld bounds the tokens in memory. Every one of them can be had again.
const maxHeld = 10_000

// pause is how long K01 works with the token that it has before it asks a K02 again that has not answered.
// Otherwise every request would wait for that, one after the other.
const pause = 10 * time.Second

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
	// asked is when K01 asked for the token, and missed when K02 last did not answer to such a question.
	asked, missed time.Time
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
	return s.token == nil || !lives(s.token)
}

// lives reports whether a token has not run out.
func lives(token *callctx.Token) bool {
	return time.Until(time.Unix(token.Expires, 0)) > 0
}

// fresh reports whether at least half of the life of a token is left. A token for another component ends
// with the one it comes from, so an old one would leave no time for the work.
func fresh(token *callctx.Token) bool {
	half := time.Duration(token.Expires-token.IssuedAt) * time.Second / 2
	return time.Until(time.Unix(token.Expires, 0)) >= half
}

// recent reports whether K01 has asked for the token within the last tenth of the time for which K02 waits
// for the next one. K02 sees only the tokens: with an older one, somebody who works all the time would lose
// their session although they have just used it.
func (s *slot) recent(idle time.Duration) bool { return time.Since(s.asked) <= idle/10 }

// token returns an access token for the area in which somebody works. It is the one of an earlier request
// as long as that one is fresh and recent, and nothing that it names has been revoked. If K02 does not
// answer to the wish for a new one, the earlier one works until it runs out.
func (s *Service) token(ctx context.Context, value string, opened *Session) (*callctx.Token, error) {
	place := s.tokens.of(opened.ID)
	place.mu.Lock()
	defer place.mu.Unlock()
	works, err := s.works(ctx, place.token, opened.Area)
	if err != nil {
		return nil, err
	}
	if works && fresh(place.token) && place.recent(opened.Idle) {
		return place.token, nil
	}
	if works && time.Since(place.missed) < pause {
		return place.token, nil
	}
	err = s.ask(ctx, value, opened, place)
	if works && errors.Is(err, ErrAway) {
		place.missed = time.Now()
		return place.token, nil
	}
	if err != nil {
		return nil, err
	}
	return place.token, nil
}

// works reports whether a token can be used in an area at all.
func (s *Service) works(ctx context.Context, token *callctx.Token, area wire.Area) (bool, error) {
	if token == nil || token.Area != area || !lives(token) {
		return false, nil
	}
	return s.provider.Good(ctx, token)
}

// renew asks K02 for a new token, whatever is left of the one that is there.
func (s *Service) renew(ctx context.Context, value string, opened *Session) error {
	place := s.tokens.of(opened.ID)
	place.mu.Lock()
	defer place.mu.Unlock()
	return s.ask(ctx, value, opened, place)
}

// ask puts a new token into its place, which is locked. Without one, everything stays as it was: also the
// time at which the session ends.
func (s *Service) ask(ctx context.Context, value string, opened *Session, place *slot) error {
	identity, err := s.store.Identity(ctx, value)
	if err != nil {
		return err
	}
	asked := time.Now()
	given, err := s.provider.Renew(ctx, identity, opened.Area)
	if err != nil {
		return err
	}
	if err := s.store.Renew(ctx, value, asked, given.Idle); err != nil {
		return err
	}
	place.token, place.asked, place.missed = given.Token, asked, time.Time{}
	return nil
}
