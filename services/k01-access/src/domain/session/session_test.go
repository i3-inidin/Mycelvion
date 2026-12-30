package session_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// store keeps the sessions of a test, and how others have ended.
type store struct {
	open  map[string]*session.Session
	ended []session.End
	// swept counts the calls of Expire, of which the first one fails.
	swept int
}

// Add implements session.Store.
func (s *store) Add(_ context.Context, value string, begun *session.Session, _ string) error {
	s.open[value] = begun
	return nil
}

// Use implements session.Store.
func (s *store) Use(_ context.Context, value string) (*session.Session, error) {
	found := s.open[value]
	if found == nil {
		return nil, nil
	}
	copied := *found
	return &copied, nil
}

// Identity implements session.Store.
func (s *store) Identity(context.Context, string) (string, error) { return "the id_token", nil }

// Move implements session.Store.
func (s *store) Move(_ context.Context, value string, area wire.Area) error {
	s.open[value].Area = area
	return nil
}

// Remove implements session.Store.
func (s *store) Remove(_ context.Context, value string) error {
	delete(s.open, value)
	return nil
}

// End implements session.Store.
func (s *store) End(_ context.Context, id wire.ID, how session.End) error {
	maps.DeleteFunc(s.open, func(_ string, each *session.Session) bool { return each.ID == id })
	s.ended = append(s.ended, how)
	return nil
}

// Expire implements session.Store.
func (s *store) Expire(context.Context) error {
	s.swept++
	if s.swept == 1 {
		return errors.New("the database does not answer")
	}
	return nil
}

// journal takes every entry, or none.
type journal struct{ failure error }

// Started implements session.Journal.
func (j journal) Started(context.Context, *session.Session) error { return j.failure }

// provider is a K02 that gives tokens of five minutes, of which some are gone already.
type provider struct {
	gone    time.Duration
	revoked bool
	failure error

	mu    sync.Mutex
	given []wire.Area
}

// Renew implements session.Provider.
func (p *provider) Renew(_ context.Context, identity string, area wire.Area) (*callctx.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failure != nil || identity != "the id_token" {
		return nil, p.failure
	}
	p.given = append(p.given, area)
	issued := time.Now().Add(-p.gone)
	return &callctx.Token{
		Subject: person, Area: area, IssuedAt: issued.Unix(), Expires: issued.Add(5 * time.Minute).Unix(),
	}, nil
}

// Good implements session.Provider.
func (p *provider) Good(context.Context, *callctx.Token) (bool, error) { return !p.revoked, nil }

// started returns a service with one session, which opens with "value".
func started(k02 *provider) (*session.Service, *store) {
	kept := &store{open: map[string]*session.Session{"value": {
		ID: wire.NewID(), Person: person, Areas: []wire.Area{"default", "works"}, Area: "default",
	}}}
	return session.New(kept, k02, journal{}), kept
}

// open opens the session several times, one after the other.
func open(t *testing.T, service *session.Service, times int) {
	t.Helper()
	for range times {
		if token, err := service.Open(t.Context(), "value"); err != nil || token.Subject != person {
			t.Fatalf("the session gives %+v, %v", token, err)
		}
	}
}

func TestASessionOpensWithItsValue(t *testing.T) {
	service, kept := started(&provider{})
	begun := &session.Session{ID: wire.NewID(), Person: person}
	value, err := service.Start(t.Context(), begun, "the id_token")
	if err != nil || len(value) != 43 || kept.open[value] != begun {
		t.Errorf("the value %q opens %+v, %v", value, kept.open[value], err)
	}
	if _, err := service.Look(t.Context(), "another value"); !errors.Is(err, session.ErrOver) {
		t.Errorf("another value gives %v", err)
	}
}

func TestNoSessionWithoutEvidence(t *testing.T) {
	kept, away := &store{open: map[string]*session.Session{}}, errors.New("k13 does not answer")
	service := session.New(kept, &provider{}, journal{away})
	value, err := service.Start(t.Context(), &session.Session{}, "the id_token")
	if !errors.Is(err, away) || value != "" || len(kept.open) != 0 || len(kept.ended) != 0 {
		t.Errorf("the value %q, %+v, %v", value, kept, err)
	}
}

func TestTheRequestsOfAPageShareAToken(t *testing.T) {
	k02 := &provider{}
	service, _ := started(k02)
	var page sync.WaitGroup
	for range 8 {
		page.Go(func() {
			if _, err := service.Open(t.Context(), "value"); err != nil {
				t.Error(err)
			}
		})
	}
	page.Wait()
	if len(k02.given) != 1 {
		t.Errorf("K02 has given %d tokens", len(k02.given))
	}
}

func TestATokenIsReplacedInTime(t *testing.T) {
	for name, each := range map[string]struct {
		k02      *provider
		expected int
	}{
		"fresh":         {&provider{gone: 2 * time.Minute}, 1},
		"half its life": {&provider{gone: 3 * time.Minute}, 3},
		"revoked":       {&provider{revoked: true}, 3},
	} {
		service, _ := started(each.k02)
		open(t, service, 3)
		if len(each.k02.given) != each.expected {
			t.Errorf("%s: K02 has given %d tokens, expected %d", name, len(each.k02.given), each.expected)
		}
	}
}

func TestASessionEndsWithThatOfK02(t *testing.T) {
	away := errors.New("k02 does not answer")
	for failure, expected := range map[error][]session.End{away: nil, session.ErrOver: {session.Expired}} {
		service, kept := started(&provider{failure: failure})
		_, err := service.Open(t.Context(), "value")
		if !errors.Is(err, failure) || !slices.Equal(kept.ended, expected) {
			t.Errorf("%v: the ends are %q, %v", failure, kept.ended, err)
		}
	}
}

func TestAPersonSignsOut(t *testing.T) {
	k02 := &provider{}
	service, kept := started(k02)
	open(t, service, 1)
	if err := service.SignOut(t.Context(), "value"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept.ended, []session.End{session.Ended}) {
		t.Errorf("the ends are %q", kept.ended)
	}
	if err := service.SignOut(t.Context(), "value"); !errors.Is(err, session.ErrOver) {
		t.Errorf("the second time gives %v", err)
	}
	if _, err := service.Open(t.Context(), "value"); !errors.Is(err, session.ErrOver) || len(k02.given) != 1 {
		t.Errorf("the session still opens: %v", err)
	}
}

func TestSessionsAreSweptEveryMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		service, kept := started(&provider{})
		var failures []error
		ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
		defer cancel()
		err := service.Sweep(ctx, func(err error) { failures = append(failures, err) })
		if err != nil || kept.swept != 3 || len(failures) != 1 {
			t.Errorf("swept %d times, %d failures, %v", kept.swept, len(failures), err)
		}
	})
}

func TestAPersonWorksInOneOfTheirAreas(t *testing.T) {
	k02 := &provider{}
	service, _ := started(k02)
	open(t, service, 1)
	if chosen, err := service.ChooseArea(t.Context(), "value", "works"); err != nil || chosen.Area != "works" {
		t.Fatalf("the person goes on in %+v, %v", chosen, err)
	}
	open(t, service, 2)
	if len(k02.given) != 2 || k02.given[1] != "works" {
		t.Errorf("the tokens are for %q", k02.given)
	}
	if _, err := service.ChooseArea(t.Context(), "value", "elsewhere"); !errors.Is(err, session.ErrForeignArea) {
		t.Errorf("an area of others gives %v", err)
	}
	if _, err := service.ChooseArea(t.Context(), "another value", "works"); !errors.Is(err, session.ErrOver) {
		t.Errorf("another value gives %v", err)
	}
}

func TestASessionEndsWhenNobodyUsesIt(t *testing.T) {
	now := time.Now()
	for _, each := range []struct{ ends, expected time.Duration }{
		{time.Hour, session.IdleLife}, {time.Minute, time.Minute},
	} {
		begun := session.Session{Used: now, Ends: now.Add(each.ends)}
		if left := begun.UnusedUntil().Sub(now); left != each.expected {
			t.Errorf("a session that ends in %s waits for %s", each.ends, left)
		}
	}
}

func TestOnlyTheApplicationKnowsTheProof(t *testing.T) {
	proof := session.Proof("value")
	if len(proof) != 43 || !session.Proves("value", proof) {
		t.Errorf("the proof is %q", proof)
	}
	for _, shown := range []string{"", "value", session.Proof("another value")} {
		if session.Proves("value", shown) {
			t.Errorf("%q is a proof as well", shown)
		}
	}
}
