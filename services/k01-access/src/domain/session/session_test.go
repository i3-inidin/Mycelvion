package session_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// store keeps the sessions of a test.
type store map[string]*session.Session

// Add implements session.Store.
func (s store) Add(_ context.Context, value string, begun *session.Session, _ string) error {
	s[value] = begun
	return nil
}

// Use implements session.Store.
func (s store) Use(_ context.Context, value string) (*session.Session, error) {
	found := s[value]
	if found == nil {
		return nil, nil
	}
	copied := *found
	return &copied, nil
}

// Identity implements session.Store.
func (s store) Identity(context.Context, string) (string, error) { return "the id_token", nil }

// Move implements session.Store.
func (s store) Move(_ context.Context, value string, area wire.Area) error {
	s[value].Area = area
	return nil
}

// Remove implements session.Store.
func (s store) Remove(_ context.Context, value string) error {
	delete(s, value)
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
func started(k02 *provider) (*session.Service, store) {
	kept := store{"value": {
		ID: wire.NewID(), Person: person, Areas: []wire.Area{"default", "works"}, Area: "default",
	}}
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
	kept, begun := store{}, &session.Session{Person: person}
	service := session.New(kept, &provider{}, journal{})
	value, err := service.Start(t.Context(), begun, "the id_token")
	if err != nil || len(value) != 43 || kept[value] != begun {
		t.Errorf("the value %q opens %+v, %v", value, kept[value], err)
	}
	if _, err := service.Look(t.Context(), "another value"); !errors.Is(err, session.ErrOver) {
		t.Errorf("another value gives %v", err)
	}
}

func TestNoSessionWithoutEvidence(t *testing.T) {
	kept, away := store{}, errors.New("k13 does not answer")
	service := session.New(kept, &provider{}, journal{away})
	value, err := service.Start(t.Context(), &session.Session{}, "the id_token")
	if !errors.Is(err, away) || value != "" || len(kept) != 0 {
		t.Errorf("the value %q, %d sessions, %v", value, len(kept), err)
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
	for failure, left := range map[error]int{away: 1, session.ErrOver: 0} {
		k02 := &provider{failure: failure}
		service, kept := started(k02)
		if _, err := service.Open(t.Context(), "value"); !errors.Is(err, failure) || len(kept) != left {
			t.Errorf("%v: %d sessions, %v", failure, len(kept), err)
		}
	}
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
