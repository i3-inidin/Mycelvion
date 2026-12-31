// How long a session goes on, and what K01 does while K02 does not answer, by a clock of the test.

package session_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// K02 sees only tokens. Somebody who works all the time must not lose their session because the token that
// K01 has is still good.
func TestWhoeverWorksKeepsTheirSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: shortest}
		service, kept := started(k02)
		for range 40 {
			open(t, service, 2)
			// The time that is left for whoever does nothing from now on.
			if left := time.Until(kept.open["value"].UnusedUntil()); left < shortest*9/10 {
				t.Fatalf("after a request the session goes on for %s", left)
			}
			time.Sleep(20 * time.Second)
		}
		// Every second time the token is older than 30 seconds.
		if len(k02.given) != 20 {
			t.Errorf("K02 has given %d tokens", len(k02.given))
		}
	})
}

func TestALookIsNoUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: shortest}
		service, _ := started(k02)
		open(t, service, 1)
		for range 4 {
			time.Sleep(time.Minute)
			if _, err := service.Look(t.Context(), "value"); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Minute)
		if _, err := service.Look(t.Context(), "value"); !errors.Is(err, session.ErrOver) || k02.asked != 1 {
			t.Errorf("after 5 minutes: %v, K02 was asked %d times", err, k02.asked)
		}
	})
}

func TestAPersonGoesOnWithTheirSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: shortest}
		service, kept := started(k02)
		open(t, service, 1)
		time.Sleep(10 * time.Second)
		// The token that K01 has is still good, but K02 would not hear of it.
		found, err := service.GoOn(t.Context(), "value")
		if err != nil || found.UnusedUntil().Sub(found.Now) != shortest || len(k02.given) != 2 {
			t.Errorf("the session goes on as %+v, %v; K02 has given %d tokens", found, err, len(k02.given))
		}
		k02.failure = session.ErrOver
		if _, err := service.GoOn(t.Context(), "value"); !errors.Is(err, session.ErrOver) ||
			!slices.Equal(kept.ended, []session.End{session.Expired}) {
			t.Errorf("without K02 the session goes on: %v, the ends are %q", err, kept.ended)
		}
	})
}

func TestATokenWorksWhileK02DoesNotAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual}
		service, kept := started(k02)
		open(t, service, 1)
		end := kept.open["value"].UnusedUntil()
		k02.failure = session.ErrAway
		time.Sleep(4 * time.Minute)
		open(t, service, 5)
		if k02.asked != 2 {
			t.Errorf("K02 was asked %d times within a moment", k02.asked)
		}
		if _, err := service.GoOn(t.Context(), "value"); !errors.Is(err, session.ErrAway) {
			t.Errorf("the session goes on without K02: %v", err)
		}
		open(t, service, 1)
		if now := kept.open["value"].UnusedUntil(); !now.Equal(end) || len(kept.ended) != 0 {
			t.Errorf("the session ends at %s and no longer at %s; the ends are %q", now, end, kept.ended)
		}
		time.Sleep(time.Minute)
		if _, err := service.Open(t.Context(), "value"); !errors.Is(err, session.ErrAway) {
			t.Errorf("a token that has run out still works: %v", err)
		}
		k02.failure = nil
		open(t, service, 1)
	})
}

func TestK02CanRefuseWhileATokenIsStillGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual}
		service, kept := started(k02)
		open(t, service, 1)
		k02.failure = session.ErrOver
		time.Sleep(4 * time.Minute)
		if _, err := service.Open(t.Context(), "value"); !errors.Is(err, session.ErrOver) ||
			!slices.Equal(kept.ended, []session.End{session.Expired}) {
			t.Errorf("the session goes on: %v, the ends are %q", err, kept.ended)
		}
	})
}

// A page that has told a person of the end signs out. K02 can still answer to an earlier question.
func TestALateTokenBringsNoSessionBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: shortest, slow: 5 * time.Second}
		service, kept := started(k02)
		kept.open["value"].Idle = shortest
		time.Sleep(shortest - 3*time.Second)
		var late error
		go func() { _, late = service.GoOn(t.Context(), "value") }()
		time.Sleep(4 * time.Second)
		if err := service.SignOut(t.Context(), "value"); !errors.Is(err, session.ErrOver) {
			t.Errorf("the time is over, but the end gives %v", err)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !errors.Is(late, session.ErrOver) || len(kept.open) != 0 || len(k02.given) != 1 {
			t.Errorf("the late token gives %v, and %d sessions are open", late, len(kept.open))
		}
		if kept.ended[0] != session.Expired {
			t.Errorf("the ends are %q", kept.ended)
		}
	})
}

func TestALateTokenIsGoodWhenNobodyHasEndedTheSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service, kept := started(&provider{idle: shortest, slow: 5 * time.Second})
		kept.open["value"].Idle = shortest
		time.Sleep(shortest - 3*time.Second)
		// K02 has got the question in time. The five seconds of its answer count.
		found, err := service.GoOn(t.Context(), "value")
		if err != nil || found.UnusedUntil().Sub(found.Now) != shortest-5*time.Second {
			t.Errorf("the session goes on as %+v, %v", found, err)
		}
	})
}
