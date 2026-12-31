// What a halt leaves to somebody who is signed in, as their browser sees it.

package main

import (
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
)

// halt halts the installation and waits until the unit has heard about it.
func (e *entrance) halt() {
	e.t.Helper()
	e.haltOnly(halt.Halt{Scope: halt.Installation})
}

// haltOnly does so for a part of it to which the person belongs.
func (e *entrance) haltOnly(part halt.Halt) {
	e.t.Helper()
	e.kernel.Halts.Set(part)
	halted := func() bool {
		status, answer := e.ask(http.MethodGet, ownPath, "")
		return status == http.StatusServiceUnavailable && answer.Code == "k01.halted.halt"
	}
	if !awaited(halted) {
		e.t.Fatal("the unit does not halt")
	}
}

func TestDuringAHaltTheApplicationStillKnowsItsSession(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.halt()
	if status, found := entrance.ask(http.MethodGet, "/web/v1/session", ""); status != http.StatusOK {
		t.Errorf("status %d, %+v", status, found)
	}
}

func TestNobodyGoesOnInAnAreaThatIsHalted(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	goOn := func() (int, view) {
		return entrance.ask(http.MethodPost, "/web/v1/session/continue", "", "Mycelvion-CSRF", own.Proof)
	}
	entrance.haltOnly(halt.Halt{Scope: halt.Area, Target: "default"})
	tokens := entrance.tokensOf()
	if status, refused := goOn(); status != http.StatusServiceUnavailable || refused.Code != "k01.halted.halt" {
		t.Errorf("status %d, %+v", status, refused)
	}
	if given := entrance.tokensOf() - tokens; given != 0 {
		t.Errorf("K02 has given %d tokens for it", given)
	}
	if status, found := entrance.ask(http.MethodGet, "/web/v1/session", ""); status != http.StatusOK {
		t.Errorf("the application learns nothing about its session: status %d, %+v", status, found)
	}
	entrance.kernel.Halts.Set(halt.Halt{Scope: halt.Area, Target: "works"})
	if !awaited(func() bool { status, _ := goOn(); return status == http.StatusOK }) {
		t.Error("the halt of another area stops the person")
	}
}

func TestAPersonLeavesAnAreaThatIsHalted(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	choose := func(area string) (int, view) {
		return entrance.ask(
			http.MethodPut, "/web/v1/session/area", `{"area":"`+area+`"}`, "Mycelvion-CSRF", own.Proof)
	}
	entrance.haltOnly(halt.Halt{Scope: halt.Area, Target: "default"})
	if status, chosen := choose("works"); status != http.StatusOK || chosen.Area != "works" {
		t.Fatalf("the person cannot leave: status %d, %+v", status, chosen)
	}
	if status, found := entrance.ask(http.MethodGet, ownPath, ""); status != http.StatusNotImplemented {
		t.Errorf("the person cannot work in the other area: status %d, %+v", status, found)
	}
	if status, refused := choose("default"); status != http.StatusServiceUnavailable ||
		refused.Code != "k01.halted.halt" {
		t.Errorf("the person gets into the halted area: status %d, %+v", status, refused)
	}
	entrance.halt()
	if status, refused := choose("works"); status != http.StatusServiceUnavailable ||
		refused.Code != "k01.halted.halt" {
		t.Errorf("during a halt of the installation: status %d, %+v", status, refused)
	}
	if _, found := entrance.ask(http.MethodGet, "/web/v1/session", ""); found.Area != "works" {
		t.Errorf("the person is in %q", found.Area)
	}
}

func TestNobodyLeavesAHaltedAreaForOneOfOthers(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	entrance.haltOnly(halt.Halt{Scope: halt.Area, Target: "default"})
	status, refused := entrance.ask(
		http.MethodPut, "/web/v1/session/area", `{"area":"elsewhere"}`, "Mycelvion-CSRF", own.Proof)
	if status != http.StatusForbidden || refused.Code != "k01.forbidden.denied" {
		t.Errorf("status %d, %+v", status, refused)
	}
	entries := entrance.kernel.Chain.Entries("system.refused")
	if len(entries) == 0 || entries[len(entries)-1].Principal != person ||
		entries[len(entries)-1].Purpose != "system.sessions" {
		t.Errorf("the entries are %+v", entries)
	}
}
