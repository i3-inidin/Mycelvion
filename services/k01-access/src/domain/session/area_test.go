// How a person goes on in another one of their areas.

package session_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/session"
)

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

func TestNobodyChangesTheAreaWithoutATokenForIt(t *testing.T) {
	k02 := &provider{idle: usual}
	service, kept := started(k02)
	open(t, service, 1)
	k02.failure = session.ErrAway
	if _, err := service.ChooseArea(t.Context(), "value", "works"); !errors.Is(err, session.ErrAway) {
		t.Errorf("without K02 the person changes the area: %v", err)
	}
	if found := kept.open["value"]; found.Area != "default" || len(kept.ended) != 0 {
		t.Errorf("the session is %+v, the ends are %q", found, kept.ended)
	}
	open(t, service, 1)
}
