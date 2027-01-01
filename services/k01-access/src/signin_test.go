// The way of a person through a sign-in, as their browser sees it.

package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// The cookies as browsers know them.
const (
	signInCookie  = "__Host-k01-sign-in"
	sessionCookie = "__Host-k01-session"
)

// cookie returns the value that the browser has for the installation, or nothing.
func (e *entrance) cookie(name string) string {
	e.t.Helper()
	home, err := url.Parse(e.home)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, each := range e.browser.Jar.Cookies(home) {
		if each.Name == name {
			return each.Value
		}
	}
	return ""
}

// firstOf returns the answer with which the way of the browser to this one has begun.
func firstOf(response *http.Response) *http.Response {
	for response.Request.Response != nil {
		response = response.Request.Response
	}
	return response
}

func TestAPersonSignsIn(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	response, _ := entrance.open(http.MethodGet, "/sign-in?return_to=/spaces")
	if reached := response.Request.URL; reached.Path != "/spaces" || reached.RawQuery != "" {
		t.Fatalf("the way of the browser ends at %s", reached)
	}
	arrived := response.Request.Response
	cookie, err := http.ParseSetCookie(arrived.Header.Get("Set-Cookie"))
	if err != nil {
		t.Fatal(err)
	}
	expected := http.Cookie{
		Name: sessionCookie, Value: cookie.Value, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode,
	}
	if cookie.String() != expected.String() || len(cookie.Value) != 43 {
		t.Errorf("the cookie of the session is %s", cookie)
	}
	entry, run := entrance.kernel.Chain.Only(t, "k01.session"), arrived.Header.Get(callctx.HeaderRun)
	if entry.Principal != person || string(entry.Run) != run || run != firstOf(response).Header.Get(callctx.HeaderRun) {
		t.Errorf("the entry is %+v, the run of the answer %q", entry, run)
	}
	if fields := string(entry.Fields); fields != `{"channel":"web","change":"started","client":"s-k01"}` {
		t.Errorf("the entry says %s", fields)
	}
}

// Such a link would end the session or leave it open beside a new one, perhaps with another account. It can also
// be in a mail ("none").
func TestALinkOfSomebodyElseBeginsNoSignIn(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn("default", "works")
	before, entries := entrance.cookie(sessionCookie), len(entrance.kernel.Chain.Entries("k01.session"))
	for _, site := range []string{"cross-site", "same-site", "none"} {
		for path, expected := range map[string]string{
			"/sign-in": "/",
			"/sign-in?fresh=true&return_to=/messages":                     "/messages",
			"/sign-in?connection=partners":                                "/?connection=partners",
			"/sign-in?connection=partners&fresh=true&return_to=/messages": "/messages?connection=partners",
			"/sign-in?connection=partners&return_to=/sign-in":             "/?connection=partners",
		} {
			response, text := entrance.send(http.MethodGet, path, "", "Sec-Fetch-Site", site)
			if response.Request.URL.RequestURI() != expected || text != applicationPage {
				t.Errorf("%s from %q leads to %s: %s", path, site, response.Request.URL, text)
			}
		}
	}
	after := len(entrance.kernel.Chain.Entries("k01.session"))
	if entrance.cookie(sessionCookie) != before || after != entries {
		t.Errorf("the browser has another session, or there are %d entries more", after-entries)
	}
	response, _ := entrance.open(http.MethodGet, "/sign-in?return_to=/messages")
	if response.StatusCode != http.StatusOK || entrance.cookie(sessionCookie) == before {
		t.Errorf("the application begins no sign-in: status %d", response.StatusCode)
	}
}

// Otherwise the application and the sign-in would send the person to each other.
func TestABrowserThatDoesNotSayWhereItComesFrom(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	before := entrance.cookie(sessionCookie)
	for _, path := range []string{"/sign-in", "/sign-in?connection=partners&fresh=true"} {
		response, text := entrance.send(http.MethodGet, path, "")
		if response.StatusCode != http.StatusBadRequest || response.Request.URL.Path != "/sign-in" ||
			!strings.Contains(text, "ask your administrator") {
			t.Errorf("%s: status %d, the page says:\n%s", path, response.StatusCode, text)
		}
	}
	if entrance.cookie(sessionCookie) != before {
		t.Error("the browser has another session")
	}
}

func TestABrowserIsTheSameInAllItsSignIns(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	entrance.open(http.MethodGet, "/sign-in")
	first := entrance.cookie(signInCookie)
	entrance.open(http.MethodGet, "/sign-in")
	if second := entrance.cookie(signInCookie); first == "" || second != first {
		t.Errorf("the browser is known as %q, then as %q", first, second)
	}
}

func TestAPersonLearnsWhyTheyAreNotSignedIn(t *testing.T) {
	entrance := enter(t, nil)
	for failure, expected := range map[string]struct {
		status int
		again  string
	}{
		"access_denied":  {http.StatusForbidden, `href="/sign-in?fresh=true"`},
		"login_required": {http.StatusForbidden, `href="/sign-in?fresh=true"`},
		"server_error":   {http.StatusServiceUnavailable, `href="/sign-in"`},
		"invalid_scope":  {http.StatusBadRequest, `href="/sign-in"`},
	} {
		entrance.kernel.Issuer.Visit(trusttest.Visitor{Failure: failure})
		response, text := entrance.open(http.MethodGet, "/sign-in")
		run, last := firstOf(response).Header.Get(callctx.HeaderRun), response.Header.Get(callctx.HeaderRun)
		if response.StatusCode != expected.status || last != run {
			t.Errorf("%s: status %d in the run %q", failure, response.StatusCode, last)
		}
		for _, part := range []string{expected.again, run} {
			if !strings.Contains(text, part) {
				t.Errorf("%s: the page does not have %q:\n%s", failure, part, text)
			}
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 || entrance.cookie(sessionCookie) != "" {
		t.Errorf("%d evidence entries, the browser has %q", len(written), entrance.cookie(sessionCookie))
	}
}

// K02 can meet the halt when the browser comes back from the IDM. K01 has not asked it anything then.
func TestAHaltAtTheReturnFromTheIDMIsAHalt(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Halted: true})
	response, text := entrance.open(http.MethodGet, "/sign-in")
	if response.StatusCode != http.StatusServiceUnavailable || response.Request.URL.Path != "/signed-in" ||
		!strings.Contains(text, "is paused") {
		t.Errorf("status %d at %s, the page says:\n%s", response.StatusCode, response.Request.URL.Path, text)
	}
}

func TestNobodySignsInWithoutK02(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Fail("temporarily_unavailable")
	response, text := entrance.open(http.MethodGet, "/sign-in")
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, expected := range []string{"angehalten", "is paused", `href=""`} {
		if !strings.Contains(text, expected) {
			t.Errorf("the page does not have %q:\n%s", expected, text)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("a stranger has caused %d evidence entries", len(written))
	}
}

// Trying again does not help: only another link does.
func TestAWrongConnectionIsAWrongAddress(t *testing.T) {
	entrance := enter(t, nil)
	for path, status := range map[string]int{
		"/sign-in?connection=partnres": http.StatusBadRequest, // K02 does not have it
		"/sign-in?connection=Partners": http.StatusBadRequest, // no connection is called like this
		"/?connection=//example.com":   http.StatusBadRequest,
	} {
		response, text := entrance.open(http.MethodGet, path)
		if response.StatusCode != status {
			t.Errorf("%s: status %d", path, response.StatusCode)
		}
		if !strings.Contains(text, "check the link") {
			t.Errorf("%s: the page says:\n%s", path, text)
		}
	}
	// A redirect address that K02 does not know is a fault of the installation, whatever the link says.
	entrance.kernel.Issuer.Fail("invalid_request")
	for _, path := range []string{"/sign-in", "/sign-in?connection=partners"} {
		response, text := entrance.open(http.MethodGet, path)
		if response.StatusCode != http.StatusServiceUnavailable ||
			!strings.Contains(text, "Your administrator can see it") {
			t.Errorf("%s: status %d, the page says:\n%s", path, response.StatusCode, text)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("a stranger has caused %d evidence entries", len(written))
	}
}

func TestNobodySignsInWithoutEvidence(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	entrance.kernel.Chain.Fail("halted.provider")
	response, _ := entrance.open(http.MethodGet, "/sign-in")
	if response.StatusCode != http.StatusServiceUnavailable || entrance.cookie(sessionCookie) != "" {
		t.Errorf("status %d, the browser has %q", response.StatusCode, entrance.cookie(sessionCookie))
	}
}

// Somebody could send a link with a code of their own, so that others work in the session of the sender.
func TestACodeOfSomebodyElseBeginsNothing(t *testing.T) {
	entrance := enter(t, nil)
	response, _ := entrance.open(http.MethodGet, "/signed-in?state=a&code=b&iss="+url.QueryEscape(entrance.home))
	if response.StatusCode != http.StatusBadRequest || entrance.cookie(sessionCookie) != "" {
		t.Errorf("status %d, the browser has %q", response.StatusCode, entrance.cookie(sessionCookie))
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("a stranger has caused %d evidence entries", len(written))
	}
}
