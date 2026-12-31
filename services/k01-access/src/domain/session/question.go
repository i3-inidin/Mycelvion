// Questions to K02 for another token (K01 LLD part 4, 3).

package session

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// patience is how long a request waits for a new token although the one that is there still works.
	patience = time.Second
	// needed is how much of its life a token must have left for a request to go on with it while there is a
	// question for another one. It is the time that K05 has for an answer (K05 LLD 6), the longest work that
	// K01 begins with a token.
	needed = time.Minute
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

// wait returns the new token. With one that works long enough it waits only shortly. One that still works is
// also what it returns when there is no answer.
func (q *question) wait(ctx context.Context, held *callctx.Token) (*callctx.Token, error) {
	var enough <-chan time.Time
	if held != nil && lasts(held) {
		enough = time.After(patience)
	}
	select {
	case <-q.done:
	case <-enough:
		return held, nil
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
	if held != nil && lives(held) && errors.Is(q.err, ErrAway) {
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

// carryOut asks K02 and wakes everybody who waits. Without a token everything else stays as it was, also the
// time at which the session ends.
func (s *Service) carryOut(ctx context.Context, value string, id wire.ID, place *slot, open *question) {
	ctx, cancel := context.WithTimeout(ctx, longest)
	defer cancel()
	token, asked, err := s.answer(ctx, value, id, open.area)
	place.mu.Lock()
	defer place.mu.Unlock()
	if err == nil {
		place.token, place.asked = token, asked
	}
	place.failure, place.failed, place.about = err, time.Now(), open.area
	open.token, open.err = token, err
	place.open = nil
	place.answered++
	close(open.done)
}

// answer returns a new token and when K01 asked for it. When K02 gives none for the session any more, it ends
// here too. The question belongs to no request, so nobody else reports a failure of it if all who have waited
// go on without the answer, and nobody else keeps a panic from ending the unit.
func (s *Service) answer(
	ctx context.Context, value string, id wire.ID, area wire.Area,
) (token *callctx.Token, asked time.Time, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			s.log.ErrorContext(ctx, "question for a token panicked", "code", "internal.unexpected",
				"reason", fmt.Sprint(reason), "stack", string(debug.Stack()))
			token, err = nil, errors.New("question for a token panicked")
		}
	}()
	token, asked, err = s.renewed(ctx, value, area)
	if errors.Is(err, ErrOver) {
		return nil, asked, errors.Join(err, s.End(ctx, id, Expired))
	}
	if err != nil {
		s.log.WarnContext(ctx, "no new token for a session", "error", err)
	}
	return token, asked, err
}

// renewed asks K02 with the id_token of the session, and notes that the session goes on.
func (s *Service) renewed(
	ctx context.Context, value string, area wire.Area,
) (token *callctx.Token, asked time.Time, err error) {
	identity, err := s.store.Identity(ctx, value)
	if err != nil {
		return nil, asked, unsaid(err)
	}
	asked = time.Now()
	given, err := s.provider.Renew(ctx, identity, area)
	if err != nil {
		return nil, asked, err
	}
	if err := s.store.Renew(ctx, value, asked, given.Idle); err != nil {
		return nil, asked, unsaid(err)
	}
	return given.Token, asked, nil
}

// unsaid adds ErrAway to a failure of what K01 itself needs, its database and K18: like the silence of K02 it
// says nothing about the session. ErrOver is no failure.
func unsaid(failure error) error {
	if errors.Is(failure, ErrOver) {
		return failure
	}
	return fmt.Errorf("%w: %w", ErrAway, failure)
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
