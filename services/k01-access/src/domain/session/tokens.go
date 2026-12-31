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

// tokens has the last token of each session.
type tokens struct {
	mu   sync.Mutex
	held map[wire.ID]*slot
}

// slot is the place for the token of one session, and for the question to K02 about it.
type slot struct {
	mu sync.Mutex
	holding
}

// holding is what a slot has at a moment.
type holding struct {
	token *callctx.Token
	// asked is when K01 asked for the token.
	asked time.Time
	// failure is why the last question brought no token, or nil. failed is when it ended, and about for which area
	// it was.
	failure error
	failed  time.Time
	about   wire.Area
	// open is the question that K02 has not answered yet, and answered how many it has.
	open     *question
	answered int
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

// now returns what is there at the moment.
func (s *slot) now() holding {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holding
}

// idle reports whether nobody has any use for a slot.
func (s *slot) idle() bool {
	held := s.now()
	return held.open == nil && !held.isResting() && (held.token == nil || !lives(held.token))
}

// lives reports whether a token has not run out.
func lives(token *callctx.Token) bool {
	return time.Until(time.Unix(token.Expires, 0)) > 0
}

// lasts reports whether a token works long enough for everything that K01 begins with it.
func lasts(token *callctx.Token) bool {
	return time.Until(time.Unix(token.Expires, 0)) >= needed
}

// isDue reports whether it is time for another token although this one still works. One reason is that less
// than half of its life is left: a token for another component ends with the one it comes from, so an old one
// would leave no time for the work. The other is that K01 has asked for it more than a tenth of the time ago
// for which K02 waits for the next one. K02 sees only the tokens: somebody who works all the time would lose
// their session although they have just used it.
func (h *holding) isDue(idle time.Duration) bool {
	half := time.Duration(h.token.Expires-h.token.IssuedAt) * time.Second / 2
	return time.Until(time.Unix(h.token.Expires, 0)) < half || time.Since(h.asked) > idle/10
}

// isResting reports whether a question has failed so lately that K01 asks none again.
func (h *holding) isResting() bool {
	return h.failure != nil && time.Since(h.failed) < pause
}

// ready returns what a request gets without another question: the token that is there, or why the last question
// has failed just now. Without either of them K01 has to ask. Nobody who has a token that works long enough
// waits for the question of somebody else.
func (h *holding) ready(works bool, idle time.Duration) (*callctx.Token, error) {
	switch {
	case works && (!h.isDue(idle) || h.open != nil && lasts(h.token)):
		return h.token, nil
	case h.open != nil || !h.isResting():
		return nil, nil
	case !errors.Is(h.failure, ErrAway):
		return nil, h.failure
	case works:
		return h.token, nil
	}
	return nil, nil
}

// token returns an access token for the area in which somebody works: the one that is there, or a new one.
func (s *Service) token(ctx context.Context, value string, opened *Session) (*callctx.Token, error) {
	place := s.tokens.of(opened.ID)
	for {
		held := place.now()
		if held.about != opened.Area {
			held.failure = nil // It says nothing about this area.
		}
		works, err := s.works(ctx, held.token, opened.Area)
		if err != nil {
			return nil, err
		}
		if token, err := held.ready(works, opened.Idle); token != nil || err != nil {
			return token, err
		}
		if !works {
			held.token = nil
		}
		asked := s.ask(ctx, value, opened, place, held.answered)
		if asked == nil {
			continue // K02 has answered somebody else meanwhile.
		}
		token, err := asked.wait(ctx, held.token)
		if asked.area == opened.Area || ctx.Err() != nil {
			return token, err
		}
		// The question was from before the person came to this area.
	}
}

// works reports whether a token can be used in an area at all.
func (s *Service) works(ctx context.Context, token *callctx.Token, area wire.Area) (bool, error) {
	if token == nil || token.Area != area || !lives(token) {
		return false, nil
	}
	return s.provider.Good(ctx, token)
}
