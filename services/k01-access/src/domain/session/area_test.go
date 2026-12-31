// How a person goes on in another one of their areas.

package session_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

// isOpen is for an area that nothing halts.
func isOpen() error { return nil }

func TestAPersonWorksInOneOfTheirAreas(t *testing.T) {
	k02 := &provider{idle: usual}
	service, _ := started(k02)
	open(t, service, 1)
	if chosen, err := service.ChooseArea(t.Context(), "value", "works", isOpen); err != nil || chosen.Area != "works" {
		t.Fatalf("the person goes on in %+v, %v", chosen, err)
	}
	open(t, service, 2)
	if len(k02.given) != 2 || k02.given[1] != "works" {
		t.Errorf("the tokens are for %q", k02.given)
	}
	_, err := service.ChooseArea(t.Context(), "value", "elsewhere", isOpen)
	if !errors.Is(err, session.ErrForeignArea) {
		t.Errorf("an area of others gives %v", err)
	}
	if _, err := service.ChooseArea(t.Context(), "another value", "works", isOpen); !errors.Is(err, session.ErrOver) {
		t.Errorf("another value gives %v", err)
	}
}

// K02 refuses a token for an area to which the person does not belong any more.
func TestNobodyChangesTheAreaWithoutATokenForIt(t *testing.T) {
	for failure, expected := range map[error][]session.End{
		session.ErrAway: nil, session.ErrOver: {session.Expired},
	} {
		k02 := &provider{idle: usual}
		service, kept := started(k02)
		open(t, service, 1)
		k02.failure = failure
		if _, err := service.ChooseArea(t.Context(), "value", "works", isOpen); !errors.Is(err, failure) {
			t.Errorf("%v: the person changes the area: %v", failure, err)
		}
		if !slices.Equal(kept.ended, expected) {
			t.Errorf("%v: the ends are %q", failure, kept.ended)
		}
		if found := kept.open["value"]; expected == nil && found.Area != "default" {
			t.Errorf("%v: the person is in %q", failure, found.Area)
		}
	}
}

func TestAnAreaCanBeHaltedWhileSomebodyChoosesIt(t *testing.T) {
	k02 := &provider{idle: usual}
	service, kept := started(k02)
	halted := errors.New("the area is halted")
	_, err := service.ChooseArea(t.Context(), "value", "works", func() error {
		if len(k02.given) == 0 {
			return nil
		}
		return halted
	})
	if found := kept.open["value"]; !errors.Is(err, halted) || found.Area != "default" {
		t.Errorf("the person is in %q: %v", found.Area, err)
	}
	if _, err := service.Open(t.Context(), "value"); err != nil || k02.given[len(k02.given)-1] != "default" {
		t.Errorf("the tokens are for %q: %v", k02.given, err)
	}
}

// A fault rests for ten seconds, but only for the area for which K01 has asked.
func TestAFaultInOneAreaDoesNotKeepSomebodyThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fault := errors.New("k02 gives an answer that nobody can read")
		k02 := &provider{idle: usual, failure: fault}
		service, _ := started(k02)
		for range 2 {
			if _, err := service.Open(t.Context(), "value"); !errors.Is(err, fault) || k02.asked != 1 {
				t.Fatalf("the request gives %v, K02 was asked %d times", err, k02.asked)
			}
		}
		k02.failure = nil
		time.Sleep(time.Second)
		chosen, err := service.ChooseArea(t.Context(), "value", "works", isOpen)
		if err != nil || chosen.Area != "works" {
			t.Errorf("the person goes on in %+v, %v", chosen, err)
		}
	})
}
