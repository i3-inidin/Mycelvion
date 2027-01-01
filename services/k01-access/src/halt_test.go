// What a halt leaves to somebody who is signed in, as their browser sees it.

package main

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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

// Whoever is to end a halt has to be signed in, and in the area of the halt.
func TestAHaltKeepsNobodyFromTheirSession(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	for _, part := range []halt.Halt{{Scope: halt.Area, Target: "default"}, {Scope: halt.Installation}} {
		entrance.haltOnly(part)
		tokens := entrance.tokensOf()
		status, found := entrance.ask(
			http.MethodPost, "/web/v1/session/continue", "", "Mycelvion-CSRF", own.Proof)
		if status != http.StatusOK || entrance.tokensOf() == tokens {
			t.Errorf("%s: the person cannot go on: status %d, %+v", part.Scope, status, found)
		}
		for _, area := range []string{"works", "default"} {
			status, chosen := entrance.ask(
				http.MethodPut, "/web/v1/session/area", `{"area":"`+area+`"}`, "Mycelvion-CSRF", own.Proof)
			if status != http.StatusOK || string(chosen.Area) != area {
				t.Errorf("%s: the person cannot go to %s: status %d, %+v", part.Scope, area, status, chosen)
			}
		}
		if status, refused := entrance.ask(http.MethodGet, ownPath, ""); status != http.StatusServiceUnavailable ||
			refused.Code != "k01.halted.halt" {
			t.Errorf("%s: the person works where nobody should: status %d, %+v", part.Scope, status, refused)
		}
	}
	entrance.kernel.Halts.Set(halt.Halt{Scope: halt.Area, Target: "default"})
	entrance.ask(http.MethodPut, "/web/v1/session/area", `{"area":"works"}`, "Mycelvion-CSRF", own.Proof)
	works := func() bool {
		status, _ := entrance.ask(http.MethodGet, ownPath, "")
		return status == http.StatusNotImplemented
	}
	if !awaited(works) {
		t.Error("the person cannot work in the other area")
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

// The application says how far a halt reaches. Who has ordered it and why is for others.
func TestAPersonLearnsHowFarAHaltReaches(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	for expected, halts := range map[string][]halt.Halt{
		`[]`: {{Scope: halt.Area, Target: "elsewhere"}, {Scope: halt.Agent, Target: "a-01h2xcejqtf2nbrexx3vqjhp42"}},
		`[{"scope":"area","area":"works","effect":"stop"}]`: {
			{Scope: halt.Area, Target: "works"}, {Scope: halt.Tool, Target: "erp-orders"},
		},
		`[{"scope":"installation","effect":"read_only"}]`: {
			{Scope: halt.System, Effect: halt.ReadOnly}, {Scope: halt.Installation, Effect: halt.ReadOnly},
		},
		`[{"scope":"installation","effect":"stop"},{"scope":"area","area":"default","effect":"stop"}]`: {
			{Scope: halt.Installation}, {Scope: halt.Area, Target: "default"},
		},
	} {
		entrance.kernel.Halts.Set(halts...)
		var told string
		if !awaited(func() bool { told = entrance.standstill(); return told == expected }) {
			t.Errorf("the application learns %s, not %s", told, expected)
		}
	}
}

// standstill returns what the session says about halts, without their times.
func (e *entrance) standstill() string {
	e.t.Helper()
	_, text := e.send(http.MethodGet, "/web/v1/session", "")
	var found struct {
		Halted []struct {
			Scope  string         `json:"scope"`
			Area   string         `json:"area,omitzero"`
			Effect string         `json:"effect"`
			Since  wire.Timestamp `json:"since,omitzero"`
		} `json:"halted"`
	}
	if err := json.Unmarshal([]byte(text), &found); err != nil {
		e.t.Fatalf("%v in %s", err, text)
	}
	for index := range found.Halted {
		each := &found.Halted[index]
		if each.Since.IsZero() != (each.Scope == "unknown") {
			e.t.Errorf("since when? %+v", each)
		}
		each.Since = wire.Timestamp{}
	}
	told, err := json.Marshal(found.Halted)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(told)
}
