// What a person can do while they are signed in, as their browser sees it.

package main

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// ownPath is one that needs an access token of the person.
const ownPath = "/api/v1/me/delegations"

// view is what the application learns about its session, or the code of an error.
type view struct {
	Code  string         `json:"code"`
	Name  wire.Pseudonym `json:"person"`
	Area  wire.Area      `json:"area"`
	Areas []wire.Area    `json:"areas"`
	Proof string         `json:"csrf"`

	Now         time.Time `json:"now"`
	UnusedUntil time.Time `json:"unused_until"`
}

// signIn lets a person sign in who belongs to some areas.
func (e *entrance) signIn(areas ...wire.Area) {
	e.t.Helper()
	e.signInAs(person, areas...)
}

// signInAs does so for anybody.
func (e *entrance) signInAs(who wire.Pseudonym, areas ...wire.Area) {
	e.t.Helper()
	e.kernel.Issuer.Visit(trusttest.Visitor{Person: who, Areas: areas})
	if response, text := e.open(http.MethodGet, "/sign-in"); e.cookie(sessionCookie) == "" {
		e.t.Fatalf("nobody is signed in: status %d, %s", response.StatusCode, text)
	}
}

// halt halts the installation and waits until the unit has heard about it.
func (e *entrance) halt() {
	e.t.Helper()
	e.kernel.Halts.Set(halt.Halt{Scope: halt.Installation})
	halted := func() bool {
		status, answer := e.ask(http.MethodGet, ownPath, "")
		return status == http.StatusServiceUnavailable && answer.Code == "k01.halted.halt"
	}
	if !awaited(halted) {
		e.t.Fatal("the unit does not halt")
	}
}

// ask lets the application send a request with pairs of a header and its value. It returns the status
// and what the answer says about the session.
func (e *entrance) ask(method, path, body string, header ...string) (int, view) {
	e.t.Helper()
	response, text := e.send(method, path, body, header...)
	var read view
	if err := json.Unmarshal([]byte(text), &read); err != nil {
		e.t.Fatalf("%s %s answers %q: %v", method, path, text, err)
	}
	return response.StatusCode, read
}

func TestTheApplicationLearnsWhoIsSignedIn(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	status, found := entrance.ask(http.MethodGet, "/web/v1/session", "")
	if status != http.StatusOK || found.Name != person || found.Area != "default" ||
		!slices.Equal(found.Areas, []wire.Area{"default", "works"}) {
		t.Errorf("status %d, %+v", status, found)
	}
	if status, found := entrance.ask(http.MethodGet, ownPath, ""); status != http.StatusNotImplemented {
		t.Errorf("status %d, %+v", status, found)
	}
	if refusal := entrance.kernel.Chain.Only(t, "system.refused"); refusal.Principal != person ||
		refusal.Purpose != "personal-memory" {
		t.Errorf("the evidence is %+v", refusal)
	}
}

// tokensOf returns how many tokens K02 has given to K01 for the person.
func (e *entrance) tokensOf() (count int) {
	for _, each := range e.kernel.Issuer.Issued() {
		if each.Subject == person && each.Audience == "k01" {
			count++
		}
	}
	return count
}

// glance looks at the session in between.
func (e *entrance) glance() (status int, found view, unseen float64) {
	e.t.Helper()
	response, text := e.open(http.MethodGet, "/web/v1/session/glance")
	var read struct {
		Session  view           `json:"session"`
		Messages map[string]any `json:"messages"`
		Code     string         `json:"code"`
	}
	if err := json.Unmarshal([]byte(text), &read); err != nil {
		e.t.Fatalf("a glance gives %q: %v", text, err)
	}
	if read.Code != "" {
		return response.StatusCode, view{Code: read.Code}, 0
	}
	unseen, _ = read.Messages["unseen"].(float64)
	return response.StatusCode, read.Session, unseen
}

func TestALookInBetweenKeepsNoSessionAlive(t *testing.T) {
	entrance := enter(t, nil)
	if status, refused, _ := entrance.glance(); status != http.StatusUnauthorized ||
		refused.Code != "k01.forbidden.signed_out" {
		t.Errorf("without a session: status %d, %+v", status, refused)
	}
	entrance.signIn("default", "works")
	if _, reason := entrance.sends(told(person), "one"); reason != "" {
		t.Fatal(reason)
	}
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	tokens := entrance.tokensOf()
	for range 3 {
		status, found, unseen := entrance.glance()
		if status != http.StatusOK || found.Name != person || found.Proof != own.Proof || unseen != 1 ||
			!found.UnusedUntil.Equal(own.UnusedUntil) || found.Now.Before(own.Now) {
			t.Errorf("status %d, %+v with %v messages", status, found, unseen)
		}
	}
	if after := entrance.tokensOf(); after != tokens {
		t.Errorf("K02 has given %d tokens because of it", after-tokens)
	}
	entrance.halt()
	if status, _, _ := entrance.glance(); status != http.StatusOK {
		t.Errorf("during a halt: status %d", status)
	}
}

func TestAPersonGoesOnWithTheirSession(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.ask(http.MethodGet, ownPath, "")
	_, before := entrance.ask(http.MethodGet, "/web/v1/session", "")
	const goOn = "/web/v1/session/continue"
	if status, refused := entrance.ask(http.MethodPost, goOn, ""); status != http.StatusForbidden ||
		refused.Code != "k01.forbidden.foreign_page" {
		t.Errorf("without the proof: status %d, %+v", status, refused)
	}
	tokens := entrance.tokensOf()
	status, after := entrance.ask(http.MethodPost, goOn, "", "Mycelvion-CSRF", before.Proof)
	if status != http.StatusOK || after.Name != person || !after.UnusedUntil.After(before.UnusedUntil) {
		t.Errorf("status %d, %+v; before %+v", status, after, before)
	}
	if given := entrance.tokensOf() - tokens; given != 1 {
		t.Errorf("K02 has given %d tokens for it", given)
	}
	// The operator can let sessions rest for less, and the newest answer of K02 counts.
	entrance.kernel.Issuer.Idle(5 * time.Minute)
	_, after = entrance.ask(http.MethodPost, goOn, "", "Mycelvion-CSRF", before.Proof)
	if left := after.UnusedUntil.Sub(after.Now); left > 5*time.Minute || left < 4*time.Minute {
		t.Errorf("a session that may rest for 5 minutes ends in %s", left)
	}
	entrance.kernel.Issuer.Fail("temporarily_unavailable")
	if status, failed := entrance.ask(http.MethodPost, goOn, "", "Mycelvion-CSRF", before.Proof); status !=
		http.StatusServiceUnavailable {
		t.Errorf("without K02 the session goes on: status %d, %+v", status, failed)
	}
	entrance.kernel.Issuer.Fail("")
	entrance.kernel.Issuer.EndSession(person)
	if status, over := entrance.ask(http.MethodPost, goOn, "", "Mycelvion-CSRF", before.Proof); status !=
		http.StatusUnauthorized || over.Code != "k01.forbidden.signed_out" {
		t.Errorf("a session that K02 has ended: status %d, %+v", status, over)
	}
}

func TestAPersonGoesOnInAnotherArea(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	entrance.ask(http.MethodGet, ownPath, "")
	_, before := entrance.ask(http.MethodGet, "/web/v1/session", "")
	status, chosen := entrance.ask(
		http.MethodPut, "/web/v1/session/area", `{"area":"works"}`, "Mycelvion-CSRF", before.Proof)
	if status != http.StatusOK || chosen.Area != "works" {
		t.Fatalf("status %d, %+v", status, chosen)
	}
	entrance.ask(http.MethodGet, ownPath, "")
	var areas []wire.Area
	for _, each := range entrance.kernel.Issuer.Issued() {
		if each.Subject == person && each.Audience == "k01" {
			areas = append(areas, each.Area)
		}
	}
	// The first one came with the code. The one for choosing the area is that of the request before.
	if !slices.Equal(areas, []wire.Area{"default", "default", "works"}) {
		t.Errorf("K01 has got tokens for %q", areas)
	}
	status, refused := entrance.ask(
		http.MethodPut, "/web/v1/session/area", `{"area":"elsewhere"}`, "Mycelvion-CSRF", before.Proof)
	if status != http.StatusForbidden || refused.Code != "k01.forbidden.denied" {
		t.Errorf("an area of others: status %d, %+v", status, refused)
	}
}

func TestAnotherPageCannotUseASession(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	for name, header := range map[string][]string{
		"without the proof":   nil,
		"with a wrong proof":  {"Mycelvion-CSRF", own.Proof[1:] + "A"},
		"from another site":   {"Mycelvion-CSRF", own.Proof, "Sec-Fetch-Site", "cross-site"},
		"from another origin": {"Mycelvion-CSRF", own.Proof, "Origin", "https://elsewhere.example.org"},
	} {
		status, refused := entrance.ask(http.MethodPut, "/web/v1/session/area", `{"area":"default"}`, header...)
		if status != http.StatusForbidden || refused.Code != "k01.forbidden.foreign_page" {
			t.Errorf("%s: status %d, %+v", name, status, refused)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 1 {
		t.Errorf("the evidence chain has %d entries, expected only the begin of the session", len(written))
	}
}

func TestAPageOfAnotherHostCannotKeepASessionAlive(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	_, own := entrance.ask(http.MethodGet, "/web/v1/session", "")
	tokens := entrance.tokensOf()
	for _, site := range []string{"same-site", "cross-site"} {
		for _, path := range []string{ownPath, "/api/v1/me/messages", "/web/v1/session"} {
			status, refused := entrance.ask(http.MethodGet, path, "", "Sec-Fetch-Site", site)
			if status != http.StatusForbidden || refused.Code != "k01.forbidden.foreign_page" {
				t.Errorf("%s from %s: status %d, %+v", path, site, status, refused)
			}
		}
	}
	// The application itself, somebody who opens the address themselves, and a browser that does not say.
	for _, header := range [][]string{{"Sec-Fetch-Site", "same-origin"}, {"Sec-Fetch-Site", "none"}, nil} {
		status, after := entrance.ask(http.MethodGet, "/web/v1/session", "", header...)
		if status != http.StatusOK || !after.UnusedUntil.Equal(own.UnusedUntil) || entrance.tokensOf() != tokens {
			t.Errorf("%q: status %d, the session was %+v and is %+v", header, status, own, after)
		}
	}
}

func TestASessionWaitsForK02(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.kernel.Issuer.Fail("temporarily_unavailable")
	if status, failed := entrance.ask(http.MethodGet, ownPath, ""); status != http.StatusServiceUnavailable {
		t.Errorf("without K02: status %d, %+v", status, failed)
	}
	if status, _ := entrance.ask(http.MethodGet, "/web/v1/session", ""); status != http.StatusOK {
		t.Errorf("without K02 the application learns nothing about its session: status %d", status)
	}
	entrance.kernel.Issuer.Fail("")
	if status, back := entrance.ask(http.MethodGet, ownPath, ""); status != http.StatusNotImplemented {
		t.Errorf("K02 is back: status %d, %+v", status, back)
	}
}

func TestASessionEndsWithThatOfK02(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.kernel.Issuer.EndSession(person)
	for _, path := range []string{ownPath, "/web/v1/session"} {
		status, over := entrance.ask(http.MethodGet, path, "")
		if status != http.StatusUnauthorized || over.Code != "k01.forbidden.signed_out" {
			t.Errorf("%s: status %d, %+v", path, status, over)
		}
	}
	if last := entrance.changes(2)[1]; string(last.Fields) != `{"channel":"web","change":"expired","client":"s-k01"}` {
		t.Errorf("the entry about the end is %+v", last)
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
