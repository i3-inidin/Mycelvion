// Tests of the memory over time: which value counts, and when K18 is asked. They run in an artificial time,
// in which an hour takes a moment.

package secrets

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	owner = "k09-connector"
	ref   = "secret/k09-connector/crm"

	// offers is an error catalogue with the refusal.
	offers = `{"contract":"k09.errors.v1","errors":[
		{"code":"internal.unexpected","status":500,"title":"Error","reaction":"abort"},
		{"code":"unavailable.credential","status":503,"title":"Not available","reaction":"abort"}]}`
)

var errAway = errors.New("k18 does not answer")

// source plays K18, which takes a second for an answer.
type source struct {
	mu      sync.Mutex
	value   string
	failure error
	reads   int
}

// say sets the next answers.
func (s *source) say(value string, failure error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value, s.failure = value, failure
}

// asked returns how often K18 was asked.
func (s *source) asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// read answers with what K18 had when it was asked.
func (s *source) read(context.Context, string) (string, time.Duration, error) {
	s.mu.Lock()
	s.reads++
	value, failure := s.value, s.failure
	s.mu.Unlock()
	time.Sleep(time.Second)
	return value, time.Hour, failure
}

// scene is a unit with its credentials, and the K18 that it asks.
type scene struct {
	*testing.T

	store *Store
	k18   *source
}

// play runs a test in its own time, with a K18 that has a first value.
func play(t *testing.T, story func(s *scene)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		k18 := &source{value: "first"}
		story(&scene{t, newStore(owner, k18.read, problem.MustLoad("k09", []byte(offers))), k18})
	})
}

// expect checks what a call gets, and how often K18 was asked since the start.
func (s *scene) expect(value string, failure error, asked int) {
	s.Helper()
	got, err := s.store.Value(s.Context(), ref)
	if got != value || !errors.Is(err, failure) || s.k18.asked() != asked {
		s.Errorf("%q, %v after %d questions, expected %q, %v after %d",
			got, err, s.k18.asked(), value, failure, asked)
	}
}

// change lets K18 say that a credential has another value.
func (s *scene) change(of, name string) {
	s.Helper()
	event, err := events.New(Events, "spiffe://test/k18-secrets", wire.NewID(), "k18.secret.changed",
		map[string]any{"owner": of, "name": name, "version": 2, "change": "rotated"})
	if err != nil {
		s.Fatal(err)
	}
	s.store.receive(event)
}

// reading lets a call begin to read the credential.
func (s *scene) reading() {
	go func() { _, _ = s.store.Value(s.Context(), ref) }()
	synctest.Wait()
}

func TestManyCallsAskOnce(t *testing.T) {
	play(t, func(s *scene) {
		var calls sync.WaitGroup
		for range 20 {
			calls.Go(func() {
				if value, err := s.store.Value(s.Context(), ref); value != "first" || err != nil {
					s.Errorf("%q, %v", value, err)
				}
			})
		}
		calls.Wait()
		s.expect("first", nil, 1)
	})
}

// Whoever waits for the question of another call can leave. The others get the answer.
func TestACallThatEndsDoesNotWait(t *testing.T) {
	play(t, func(s *scene) {
		s.reading()
		ctx, cancel := context.WithTimeout(s.Context(), time.Millisecond)
		defer cancel()
		begin := time.Now()
		if _, err := s.store.Value(ctx, ref); !errors.Is(err, context.DeadlineExceeded) {
			s.Errorf("got %v", err)
		}
		if waited := time.Since(begin); waited != time.Millisecond {
			s.Errorf("it took %s", waited)
		}
		s.expect("first", nil, 1)
	})
}

func TestAValueEnds(t *testing.T) {
	play(t, func(s *scene) {
		s.expect("first", nil, 1)
		s.k18.say("", errAway)
		time.Sleep(time.Hour - 2*time.Second)
		s.expect("first", nil, 1)
		// From here on the old value is not used, whether K18 answers or not.
		time.Sleep(time.Second)
		s.expect("", errAway, 2)
		s.expect("", errAway, 2)
		s.k18.say("second", nil)
		time.Sleep(pause)
		s.expect("second", nil, 3)
	})
}

func TestAChangedValueIsGivenUp(t *testing.T) {
	play(t, func(s *scene) {
		s.expect("first", nil, 1)
		s.k18.say("second", nil)
		s.change("k10-adapter", "crm")
		s.change(owner, "another")
		s.expect("first", nil, 1)
		s.change(owner, "crm")
		s.expect("second", nil, 2)
	})
}

// The answer to a question that was asked before the change may be the old value.
func TestAChangeDuringTheQuestion(t *testing.T) {
	play(t, func(s *scene) {
		s.reading()
		s.k18.say("second", nil)
		s.change(owner, "crm")
		s.expect("second", nil, 2)
	})
}

func TestARefusedValueIsReadOncePerMinute(t *testing.T) {
	play(t, func(s *scene) {
		s.expect("first", nil, 1)
		s.store.Refused(ref)
		s.expect("first", nil, 1)
		time.Sleep(again)
		s.expect("first", nil, 2)
		time.Sleep(again)
		s.expect("first", nil, 2)
	})
}

// K18 would not give the credential of another unit either; it is not asked for it.
func TestACredentialOfAnotherUnit(t *testing.T) {
	play(t, func(s *scene) {
		for _, foreign := range []string{"secret/k10-adapter/crm", "secret/k09-connector/", "crm", ""} {
			s.store.Refused(foreign)
			_, err := s.store.Value(s.Context(), foreign)
			if failure, known := problem.As(err); !known || !failure.HasReason(missing) {
				s.Errorf("%q: %v", foreign, err)
			}
		}
		if s.k18.asked() != 0 {
			s.Errorf("K18 was asked %d times", s.k18.asked())
		}
	})
}
