package session_test

import (
	"context"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// store keeps the sessions of a test.
type store map[string]*session.Session

// Add implements session.Store.
func (s store) Add(_ context.Context, value string, begun *session.Session) error {
	s[value] = begun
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

func TestASessionOpensWithItsValue(t *testing.T) {
	kept, begun := store{}, &session.Session{Person: "p-01h2xcejqtf2nbrexx3vqjhp41"}
	value, err := session.New(kept, journal{}).Start(t.Context(), begun)
	if err != nil || len(value) != 43 || kept[value] != begun {
		t.Errorf("the value %q opens %+v, %v", value, kept[value], err)
	}
}

func TestNoSessionWithoutEvidence(t *testing.T) {
	kept, away := store{}, errors.New("k13 does not answer")
	value, err := session.New(kept, journal{away}).Start(t.Context(), &session.Session{})
	if !errors.Is(err, away) || value != "" || len(kept) != 0 {
		t.Errorf("the value %q, %d sessions, %v", value, len(kept), err)
	}
}
