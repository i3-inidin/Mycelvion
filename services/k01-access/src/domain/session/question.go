// Questions to K02 for another token (K01 LLD part 4, 3).

package session

import (
	"context"
	"errors"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// patience is how long a request waits for a new token although the one that is there still works.
	patience = time.Second
	// longest is how long a question can take, together with what K01 needs from K18 and its database.
	longest = 20 * time.Second
	// pause is how long K01 does not ask K02 again after a failure. Otherwise every request would do it.
	pause = 10 * time.Second
)

// question is one for a new token. All requests of a session share it.
type question struct {
	area wire.Area
	// done is closed when the token is there, or the reason why there is none.
	done  chan struct{}
	token *callctx.Token
	err   error
}

// wait returns the new token. With one that still works it waits only shortly, and also returns that one
// when K02 does not answer.
func (q *question) wait(ctx context.Context, held *callctx.Token) (*callctx.Token, error) {
	var enough <-chan time.Time
	if held != nil {
		enough = time.After(patience)
	}
	select {
	case <-q.done:
	case <-enough:
		return held, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	if held != nil && errors.Is(q.err, ErrAway) {
		return held, nil
	}
	return q.token, q.err
}

// ask returns the question that is open, or begins one. It returns nil if K02 has answered another one
// since somebody has looked, because there may be a new token.
func (s *Service) ask(
	ctx context.Context, value string, opened *Session, place *slot, answered int,
) *question {
	place.mu.Lock()
	defer place.mu.Unlock()
	if place.open != nil {
		return place.open
	}
	if place.answered != answered {
		return nil
	}
	place.open = &question{area: opened.Area, done: make(chan struct{})}
	// Others may wait for the same answer, so it does not end with the request that has asked.
	go s.carryOut(context.WithoutCancel(ctx), value, opened.ID, place, place.open)
	return place.open
}

// carryOut asks K02 and wakes everybody who waits. When K02 gives no token for the session any more, it ends
// here too. Without a token everything else stays as it was, also the time at which the session ends.
func (s *Service) carryOut(ctx context.Context, value string, id wire.ID, place *slot, open *question) {
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	found, err := s.renewed(ctx, value, open.area)
	if errors.Is(err, ErrOver) {
		err = errors.Join(err, s.End(ctx, id, Expired))
	}
	place.mu.Lock()
	defer place.mu.Unlock()
	if err == nil {
		place.token, place.asked = found.token, found.asked
	}
	place.failure, place.failed = found.failure, found.failed
	open.token, open.err = found.token, err
	place.open = nil
	place.answered++
	close(open.done)
}

// renewed returns a new token of K02, or how it has failed. A failure of what K01 itself needs for that is no
// reason to leave K02 alone, so that one is only the error.
func (s *Service) renewed(ctx context.Context, value string, area wire.Area) (found holding, err error) {
	identity, err := s.store.Identity(ctx, value)
	if err != nil {
		return holding{}, err
	}
	asked := time.Now()
	given, err := s.provider.Renew(ctx, identity, area)
	if err != nil {
		return holding{failure: err, failed: time.Now()}, err
	}
	if err := s.store.Renew(ctx, value, asked, given.Idle); err != nil {
		return holding{}, err
	}
	return holding{token: given.Token, asked: asked}, nil
}

// renew gets a new token, whatever is left of the one that is there. A question that is open already is as
// good as another one.
func (s *Service) renew(ctx context.Context, value string, opened *Session) error {
	place := s.tokens.of(opened.ID)
	for {
		asked := s.ask(ctx, value, opened, place, place.now().answered)
		if asked == nil {
			continue
		}
		_, err := asked.wait(ctx, nil)
		if asked.area == opened.Area || ctx.Err() != nil {
			return err
		}
	}
}
