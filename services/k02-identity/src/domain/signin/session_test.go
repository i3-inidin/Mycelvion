// Tests of the rules for codes and the end of sessions (K02 LLD part 4, 4): each rule has a case that
// breaks it.

package signin_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/signin"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// verifier is the value that only the client knows.
var verifier = strings.Repeat("v", 43)

// shelf keeps the sessions of a test by the code that has begun them.
type shelf struct {
	sessions map[string]tokens.Session
	lost     error
}

// Start implements signin.Store.
func (s *shelf) Start(
	_ context.Context, begun tokens.Opened, code string, life time.Duration,
) (time.Time, error) {
	if s.lost != nil {
		return time.Time{}, s.lost
	}
	s.sessions[code] = begun.Session
	return time.Now().Add(life), nil
}

// Use implements signin.Store. The test has no idle sessions.
func (s *shelf) Use(_ context.Context, id wire.ID, _ time.Duration) (*tokens.Session, error) {
	for _, session := range s.sessions {
		if session.ID == id {
			return &session, s.lost
		}
	}
	return nil, s.lost
}

// End implements signin.Store.
func (s *shelf) End(_ context.Context, id wire.ID, client wire.Pseudonym) (bool, error) {
	for code, session := range s.sessions {
		if session.ID == id && session.Client != client {
			return true, s.lost
		}
		if session.ID == id {
			delete(s.sessions, code)
		}
	}
	return false, s.lost
}

// EndOf implements signin.Store.
func (s *shelf) EndOf(_ context.Context, code string) (bool, error) {
	_, found := s.sessions[code]
	delete(s.sessions, code)
	return found, s.lost
}

// code signs a person in and returns the code, and what the client shows with it.
func (b *bench) code() (tokens.Holder, tokens.Code) {
	b.t.Helper()
	challenge, wanted := sha256.Sum256([]byte(verifier)), request()
	wanted.Challenge = base64.RawURLEncoding.EncodeToString(challenge[:])
	step, err := b.finish(b.begin(wanted))
	if err != nil || step.Failure != nil {
		b.t.Fatalf("back from the IDM: %+v, %v", step, err)
	}
	return tokens.Holder{Name: "k01-web", Key: wanted.Key}, tokens.Code{
		Value: b.answer(step).Get("code"), Client: wanted.Client, Redirect: home, Verifier: verifier,
	}
}

// sessions returns the sessions of an installation that keeps them on a shelf.
func (b *bench) sessions() (*signin.Sessions, *shelf) {
	kept := &shelf{sessions: map[string]tokens.Session{}}
	return signin.NewSessions(b, kept, signin.Limits{Life: time.Hour, Idle: time.Minute}), kept
}

func TestACodeIsWorthOneSession(t *testing.T) {
	bench := newBench(t)
	sessions, kept := bench.sessions()
	holder, code := bench.code()
	begun, err := sessions.Open(t.Context(), holder, code)
	if err != nil {
		t.Fatal(err)
	}
	if begun.Person != person || begun.Client != "s-k01-web" || begun.Scope.String() != "read:knowledge read:model" ||
		!begun.SignedIn.Equal(bench.said.SignedIn) || time.Until(begun.Ends) < 59*time.Minute {
		t.Errorf("session %+v", begun.Session)
	}
	if begun.Nonce != "nonce of k01" || begun.Class != "1" || !reflect.DeepEqual(begun.Methods, []string{"pwd"}) {
		t.Errorf("sign-in %+v", begun)
	}
	if found, err := sessions.Use(t.Context(), begun.ID); err != nil || found.Person != person {
		t.Errorf("the session is %+v, %v", found, err)
	}

	if _, err := sessions.Open(t.Context(), holder, code); !errors.Is(err, tokens.ErrNoSession) {
		t.Errorf("the second time: %v", err)
	}
	if _, err := sessions.Use(t.Context(), begun.ID); !errors.Is(err, tokens.ErrNoSession) || len(kept.sessions) != 0 {
		t.Errorf("the session of a code that came twice goes on: %v", err)
	}
}

func TestASessionSaysHowLongItRestsAndWhatProvesIt(t *testing.T) {
	bench := newBench(t)
	sessions, _ := bench.sessions()
	holder, code := bench.code()
	begun, err := sessions.Open(t.Context(), holder, code)
	if err != nil || begun.Idle != time.Minute || begun.Assertion != bench.said.Assertion {
		t.Fatalf("a new session: %+v, %v", begun, err)
	}
	if found, err := sessions.Use(t.Context(), begun.ID); err != nil || found.Idle != time.Minute {
		t.Errorf("the session later: %+v, %v", found, err)
	}
}

func TestACodeIsOnlyForWhoAskedForIt(t *testing.T) {
	for name, change := range map[string]func(holder *tokens.Holder, code *tokens.Code){
		"another unit":     func(h *tokens.Holder, _ *tokens.Code) { h.Name = "k01-front" },
		"another client":   func(_ *tokens.Holder, c *tokens.Code) { c.Client = "s-k01" },
		"another address":  func(_ *tokens.Holder, c *tokens.Code) { c.Redirect = home + "?again=1" },
		"another verifier": func(_ *tokens.Holder, c *tokens.Code) { c.Verifier = strings.Repeat("w", 43) },
		"the challenge":    func(_ *tokens.Holder, c *tokens.Code) { c.Verifier = request().Challenge },
		"another key":      func(h *tokens.Holder, _ *tokens.Code) { h.Key = strings.Repeat("l", 43) },
		"unknown code":     func(_ *tokens.Holder, c *tokens.Code) { c.Value = "x" },
	} {
		bench := newBench(t)
		sessions, kept := bench.sessions()
		holder, code := bench.code()
		change(&holder, &code)
		if begun, err := sessions.Open(t.Context(), holder, code); !errors.Is(err, tokens.ErrNoSession) {
			t.Errorf("%s: %+v, %v", name, begun, err)
		}
		if len(kept.sessions) != 0 {
			t.Errorf("%s: a session has begun", name)
		}
	}
}

func TestOnlyItsClientEndsASession(t *testing.T) {
	bench := newBench(t)
	sessions, kept := bench.sessions()
	holder, code := bench.code()
	begun, err := sessions.Open(t.Context(), holder, code)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.End(t.Context(), begun.ID, "s-k01"); !errors.Is(err, signin.ErrOtherClient) {
		t.Errorf("another client: %v", err)
	}
	for _, round := range []string{"first", "second"} {
		if err := sessions.End(t.Context(), begun.ID, "s-k01-web"); err != nil || len(kept.sessions) != 0 {
			t.Errorf("the %s time: %v", round, err)
		}
	}
	kept.lost = errors.New("no database")
	if err := sessions.End(t.Context(), begun.ID, "s-k01-web"); !errors.Is(err, kept.lost) {
		t.Errorf("without the database: %v", err)
	}
}
