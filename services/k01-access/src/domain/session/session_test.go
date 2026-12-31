package session_test

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

const (
	person = "p-01h2xcejqtf2nbrexx3vqjhp41"
	// usual and shortest are times for which K02 can wait for the next token.
	usual, shortest = 30 * time.Minute, 5 * time.Minute
)

// store keeps the sessions of a test, and how others have ended.
type store struct {
	mu    sync.Mutex
	open  map[string]*session.Session
	ended []session.End
}

// Add implements session.Store.
func (s *store) Add(_ context.Context, value string, begun *session.Session, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open[value] = begun
	return nil
}

// Find implements session.Store. A session whose time is over is there until somebody takes it away.
func (s *store) Find(_ context.Context, value string) (*session.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.open[value]
	if found == nil || !time.Now().Before(found.UnusedUntil()) {
		return nil, nil
	}
	copied := *found
	copied.Now = time.Now()
	return &copied, nil
}

// Renew implements session.Store.
func (s *store) Renew(_ context.Context, value string, asked time.Time, idle time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.open[value]
	if found == nil {
		return session.ErrOver
	}
	found.Used, found.Idle = asked, idle
	return nil
}

// Close implements session.Store.
func (s *store) Close(_ context.Context, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[value] != nil {
		delete(s.open, value)
		s.ended = append(s.ended, session.Expired)
	}
	return nil
}

// Identity implements session.Store.
func (s *store) Identity(context.Context, string) (string, error) { return "the id_token", nil }

// Move implements session.Store.
func (s *store) Move(_ context.Context, value string, area wire.Area) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open[value].Area = area
	return nil
}

// Remove implements session.Store.
func (s *store) Remove(_ context.Context, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, value)
	return nil
}

// End implements session.Store.
func (s *store) End(_ context.Context, id wire.ID, how session.End) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.open, func(_ string, each *session.Session) bool { return each.ID == id })
	s.ended = append(s.ended, how)
	return nil
}

// Expire implements session.Store. Time is a matter of the database.
func (s *store) Expire(context.Context) error { return nil }

// journal takes every entry, or none.
type journal struct{ failure error }

// Started implements session.Journal.
func (j journal) Started(context.Context, *session.Session) error { return j.failure }

// provider is a K02 that gives tokens of five minutes, of which some are gone already.
type provider struct {
	gone    time.Duration
	idle    time.Duration
	revoked bool
	failure error
	// slow is how long it takes for an answer.
	slow time.Duration
	// asked counts all questions, also those without an answer.
	asked int

	mu    sync.Mutex
	given []wire.Area
}

// Renew implements session.Provider.
func (p *provider) Renew(_ context.Context, identity string, area wire.Area) (*session.Renewal, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if p.slow > 0 {
		time.Sleep(p.slow)
	}
	if p.failure != nil || identity != "the id_token" {
		return nil, p.failure
	}
	p.given = append(p.given, area)
	issued := time.Now().Add(-p.gone)
	return &session.Renewal{Idle: cmp.Or(p.idle, usual), Token: &callctx.Token{
		Subject: person, Area: area, IssuedAt: issued.Unix(), Expires: issued.Add(5 * time.Minute).Unix(),
	}}, nil
}

// Good implements session.Provider.
func (p *provider) Good(context.Context, *callctx.Token) (bool, error) { return !p.revoked, nil }

// started returns a service with one session, which opens with "value".
func started(k02 *provider) (*session.Service, *store) {
	kept := &store{open: map[string]*session.Session{"value": {
		ID: wire.NewID(), Person: person, Areas: []wire.Area{"default", "works"}, Area: "default",
		Used: time.Now(), Idle: usual, Ends: time.Now().Add(time.Hour),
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
	k02 := &provider{idle: usual}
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
		"fresh":         {&provider{idle: usual, gone: 2 * time.Minute}, 1},
		"half its life": {&provider{idle: usual, gone: 3 * time.Minute}, 3},
		"revoked":       {&provider{idle: usual, revoked: true}, 3},
	} {
		service, _ := started(each.k02)
		open(t, service, 3)
		if len(each.k02.given) != each.expected {
			t.Errorf("%s: K02 has given %d tokens, expected %d", name, len(each.k02.given), each.expected)
		}
	}
}

func TestASessionEndsWithThatOfK02(t *testing.T) {
	for failure, expected := range map[error][]session.End{
		session.ErrAway: nil, session.ErrOver: {session.Expired},
	} {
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

func TestAPersonWorksInOneOfTheirAreas(t *testing.T) {
	k02 := &provider{idle: usual}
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
		{time.Hour, usual - time.Minute}, {time.Minute, time.Minute},
	} {
		begun := session.Session{Used: now.Add(-time.Minute), Idle: usual, Ends: now.Add(each.ends)}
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
