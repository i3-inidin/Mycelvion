// What K01 does when K02 fails or takes its time, by a clock of the test.

package session_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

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

// waited opens the session once and returns how long that took.
func waited(t *testing.T, service *session.Service) time.Duration {
	t.Helper()
	begun := time.Now()
	open(t, service, 1)
	return time.Since(begun)
}

func TestNobodyWithATokenWaitsLongForK02(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual, slow: 5 * time.Second}
		service, _ := started(k02)
		if took := waited(t, service); took != 5*time.Second {
			t.Errorf("without a token the request takes %s", took)
		}
		time.Sleep(3 * time.Minute)
		if took := waited(t, service); took != time.Second {
			t.Errorf("whoever asks waits for %s", took)
		}
		if took := waited(t, service); took != 0 {
			t.Errorf("whoever does not ask waits for %s", took)
		}
		// The answer is not lost: it lets the session go on, and brings the token for the next requests.
		time.Sleep(5 * time.Second)
		if took := waited(t, service); took != 0 || k02.asked != 2 || len(k02.given) != 2 {
			t.Errorf("after the answer: %s, K02 was asked %d times", took, k02.asked)
		}
	})
}

func TestASessionEndsAlthoughNobodyWaitsForTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual}
		service, kept := started(k02)
		open(t, service, 1)
		time.Sleep(3 * time.Minute)
		k02.slow, k02.failure = 5*time.Second, session.ErrOver
		open(t, service, 1)
		time.Sleep(5 * time.Second)
		if _, err := service.Open(t.Context(), "value"); !errors.Is(err, session.ErrOver) ||
			!slices.Equal(kept.ended, []session.End{session.Expired}) {
			t.Errorf("the session goes on: %v, the ends are %q", err, kept.ended)
		}
	})
}

// K01 does not hide a fault behind the token that it has, and does not ask K02 with every request.
func TestAFaultOfK02IsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fault := errors.New("k02 does not say how long the session waits")
		k02 := &provider{idle: usual}
		service, kept := started(k02)
		open(t, service, 1)
		k02.failure = fault
		time.Sleep(4 * time.Minute)
		for range 5 {
			if _, err := service.Open(t.Context(), "value"); !errors.Is(err, fault) {
				t.Errorf("the request gives %v", err)
			}
		}
		if k02.asked != 2 || len(kept.ended) != 0 {
			t.Errorf("K02 was asked %d times, the ends are %q", k02.asked, kept.ended)
		}
		k02.failure = nil
		time.Sleep(10 * time.Second)
		open(t, service, 1)
	})
}

// A question can be open for the area in which the person was before.
func TestATokenIsForTheAreaOfThePerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual, slow: time.Second}
		service, _ := started(k02)
		go func() { _, _ = service.Open(t.Context(), "value") }()
		synctest.Wait()
		if _, err := service.ChooseArea(t.Context(), "value", "works", isOpen); err != nil {
			t.Fatal(err)
		}
		token, err := service.Open(t.Context(), "value")
		if err != nil || token.Area != "works" || k02.asked != 2 {
			t.Errorf("the token is %+v, %v; K02 was asked %d times", token, err, k02.asked)
		}
	})
}

// A token of ten seconds is not enough for the work that a request begins with it.
func TestNobodyGoesOnWithATokenThatIsNearlyOver(t *testing.T) {
	for name, each := range map[string]struct {
		slow              time.Duration
		failure, expected error
	}{
		"K02 answers":                   {5 * time.Second, nil, nil},
		"K02 fails":                     {5 * time.Second, session.ErrAway, nil},
		"K02 fails when the time is up": {15 * time.Second, session.ErrAway, session.ErrAway},
	} {
		synctest.Test(t, func(t *testing.T) {
			k02 := &provider{idle: usual}
			service, _ := started(k02)
			open(t, service, 1)
			time.Sleep(4*time.Minute + 50*time.Second)
			k02.slow, k02.failure = each.slow, each.failure
			begun := time.Now()
			var page sync.WaitGroup
			for range 2 {
				page.Go(func() {
					token, err := service.Open(t.Context(), "value")
					if took := time.Since(begun); took != each.slow || !errors.Is(err, each.expected) {
						t.Errorf("%s: after %s: %v", name, took, err)
					}
					if err == nil && each.failure == nil && time.Until(time.Unix(token.Expires, 0)) < time.Minute {
						t.Errorf("%s: the request goes on with the old token", name)
					}
				})
			}
			page.Wait()
			if k02.asked != 2 {
				t.Errorf("%s: K02 was asked %d times", name, k02.asked)
			}
		})
	}
}

// K18 has the key for the id_token, and the database the session.
func TestATokenWorksWhileK01CannotAsk(t *testing.T) {
	fault := errors.New("a fault of k18 or the database")
	for name, breaks := range map[string]func(kept *store){
		"the id_token stays closed": func(kept *store) { kept.closed = fault },
		"nothing can be noted":      func(kept *store) { kept.full = fault },
	} {
		synctest.Test(t, func(t *testing.T) {
			service, kept := started(&provider{idle: usual})
			open(t, service, 1)
			breaks(kept)
			time.Sleep(4 * time.Minute)
			open(t, service, 5)
			if kept.shown != 2 || len(kept.ended) != 0 {
				t.Errorf("%s: K01 has tried it %d times, the ends are %q", name, kept.shown, kept.ended)
			}
			time.Sleep(time.Minute)
			if _, err := service.Open(t.Context(), "value"); !errors.Is(err, fault) {
				t.Errorf("%s: without a token that works the request gives %v", name, err)
			}
		})
	}
}

func TestAQuestionOutlivesTheRequestThatAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual, slow: 5 * time.Second}
		service, _ := started(k02)
		ctx, leave := context.WithTimeout(t.Context(), time.Second)
		defer leave()
		var gone error
		go func() { _, gone = service.Open(ctx, "value") }()
		synctest.Wait()
		if took := waited(t, service); took != 5*time.Second || k02.asked != 1 {
			t.Errorf("the others wait for %s, K02 was asked %d times", took, k02.asked)
		}
		synctest.Wait()
		if !errors.Is(gone, context.DeadlineExceeded) {
			t.Errorf("whoever has asked and left gets %v", gone)
		}
	})
}

func TestNobodyWaitsForeverForK02(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service, _ := started(&provider{idle: usual, slow: time.Hour})
		begun := time.Now()
		_, err := service.Open(t.Context(), "value")
		if took := time.Since(begun); took != 20*time.Second || !errors.Is(err, session.ErrAway) {
			t.Errorf("after %s: %v", took, err)
		}
	})
}

func TestASignOutCountsWhileAQuestionIsOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service, kept := started(&provider{idle: usual, slow: 5 * time.Second})
		var late error
		go func() { _, late = service.Open(t.Context(), "value") }()
		synctest.Wait()
		if err := service.SignOut(t.Context(), "value"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if !errors.Is(late, session.ErrOver) || !slices.Equal(kept.ended, []session.End{session.Ended}) {
			t.Errorf("the question gives %v, the ends are %q", late, kept.ended)
		}
	})
}

func TestGoingOnJoinsAnOpenQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual, slow: 5 * time.Second}
		service, _ := started(k02)
		go func() { _, _ = service.Open(t.Context(), "value") }()
		time.Sleep(2 * time.Second)
		begun := time.Now()
		found, err := service.GoOn(t.Context(), "value")
		if took := time.Since(begun); err != nil || took != 3*time.Second || k02.asked != 1 {
			t.Errorf("after %s: %+v, %v; K02 was asked %d times", took, found, err, k02.asked)
		}
	})
}

// The question runs outside of a request, where a panic would end the unit for everybody.
func TestAPanicEndsOnlyTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		k02 := &provider{idle: usual, broken: true}
		_, kept := started(k02)
		log := servicetest.NewLog()
		service := session.New(kept, k02, journal{}, slog.New(log))
		_, err := service.Open(t.Context(), "value")
		if err == nil || errors.Is(err, session.ErrAway) || errors.Is(err, session.ErrOver) {
			t.Errorf("the request gives %v", err)
		}
		if code := log.Attribute(t, "question for a token panicked", "code"); code != "internal.unexpected" {
			t.Errorf("the log has the code %q", code)
		}
		k02.broken = false
		time.Sleep(10 * time.Second)
		open(t, service, 1)
	})
}
