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

func TestASignInBeginsAtK02(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	response, _ := entrance.open(http.MethodGet, "/sign-in?return_to=/spaces")
	reached := response.Request.URL
	if reached.Path != "/signed-in" || reached.Query().Get("code") == "" || reached.Query().Get("state") == "" {
		t.Errorf("the browser comes back to %s", reached)
	}
	first := entrance.cookie("__Host-k01-sign-in")
	entrance.open(http.MethodGet, "/sign-in")
	if second := entrance.cookie("__Host-k01-sign-in"); first == "" || second != first {
		t.Errorf("the browser is known as %q, then as %q", first, second)
	}
}

func TestNobodySignsInWithoutK02(t *testing.T) {
	entrance := enter(t, nil)
	entrance.kernel.Issuer.Fail("temporarily_unavailable")
	response, text := entrance.open(http.MethodGet, "/sign-in")
	run := response.Header.Get(callctx.HeaderRun)
	if response.StatusCode != http.StatusServiceUnavailable || run == "" {
		t.Fatalf("status %d, run %q", response.StatusCode, run)
	}
	for _, expected := range []string{"einigen Minuten", "in a few minutes", `href="/sign-in"`, run} {
		if !strings.Contains(text, expected) {
			t.Errorf("the page does not have %q:\n%s", expected, text)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("a stranger has caused %d evidence entries", len(written))
	}
}
