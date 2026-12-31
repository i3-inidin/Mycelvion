// The web application as somebody finds it who opens it in a browser.

package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/application"
)

const (
	applicationPage = `<!doctype html><script type="module" src="/assets/app-A1.js"></script>`
	script          = "let a;"
	conversation    = "/conversations/019b7000-0000-7000-8000-000000000002"
)

// withApplication puts a small application where the unit looks for one, and runs the tests.
func withApplication(run func() int) int {
	directory, err := os.MkdirTemp("", "k01-application-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(directory) }()
	files := map[string][]byte{"index.html": []byte(applicationPage), "assets/app-A1.js": []byte(script)}
	if err := os.Mkdir(filepath.Join(directory, "assets"), 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(directory, filepath.FromSlash(name)), content, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	applicationPlace, applicationDigest = directory, application.Digest(files)
	return run()
}

// asPerson opens an address as a browser does when a person wants to go there.
func (e *entrance) asPerson(path string) (*http.Response, string) {
	e.t.Helper()
	return e.send(http.MethodGet, path, "", "Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
}

// Nobody has signed in yet, and nothing works that needs anybody but K01.
func TestTheApplicationOpensForEverybodyAlsoDuringAHalt(t *testing.T) {
	entrance := enter(t, nil)
	entrance.signIn()
	entrance.halt()
	entrance.anotherBrowser()
	before := len(entrance.kernel.Chain.Entries(""))
	for _, path := range []string{"/", conversation} {
		response, text := entrance.asPerson(path)
		if response.StatusCode != http.StatusOK || text != applicationPage {
			t.Errorf("%s: status %d, %s", path, response.StatusCode, text)
		}
		header := response.Header
		if header.Get("Content-Type") != "text/html; charset=utf-8" || header.Get("Cache-Control") != "no-store" ||
			header.Get(callctx.HeaderRun) == "" {
			t.Errorf("%s has the headers %v", path, header)
		}
		policy := header.Get("Content-Security-Policy")
		if !strings.HasPrefix(policy, "default-src 'self';") || !strings.Contains(policy, "frame-ancestors 'none'") ||
			strings.Contains(policy, "unsafe") {
			t.Errorf("%s has the policy %q", path, policy)
		}
	}
	response, text := entrance.open(http.MethodGet, "/assets/app-A1.js")
	header := response.Header
	if response.StatusCode != http.StatusOK || text != script ||
		header.Get("Content-Type") != "text/javascript; charset=utf-8" ||
		header.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the script: status %d, %q, %v", response.StatusCode, text, header)
	}
	if after := len(entrance.kernel.Chain.Entries("")); after != before {
		t.Errorf("strangers have filled the evidence chain with %d entries", after-before)
	}
}

// A browser that has the page of another version must ask again for its files, and must not keep a refusal.
func TestWhereNothingIsSomebodyFindsTheWayBack(t *testing.T) {
	entrance := enter(t, nil)
	for path, status := range map[string]int{
		"/assets/app-B2.js":  http.StatusNotFound,
		"/assets/index.html": http.StatusNotFound,
		"/conversations/one": http.StatusBadRequest,
		"/nowhere":           http.StatusNotFound,
		"/index.html":        http.StatusNotFound,
	} {
		response, text := entrance.asPerson(path)
		header := response.Header
		if response.StatusCode != status || header.Get("Content-Type") != "text/html; charset=utf-8" ||
			header.Get("Cache-Control") != "no-store" || header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: status %d, %v", path, response.StatusCode, header)
		}
		if !strings.Contains(text, "This address is incomplete or wrong.") || !strings.Contains(text, `<a href="/">`) {
			t.Errorf("%s says\n%s", path, text)
		}
	}
	response, text := entrance.open(http.MethodGet, "/nowhere")
	if response.StatusCode != http.StatusNotFound || !strings.Contains(text, `"k01.invalid.not_found"`) {
		t.Errorf("a program gets status %d, %s", response.StatusCode, text)
	}
}

// This test changes what all others need, so none of them runs beside it.
func TestTheUnitDoesNotStartWithAnotherApplication(t *testing.T) {
	built := applicationDigest
	defer func() { applicationDigest = built }()
	kernel := trusttest.New(t)
	for digest, expected := range map[string]string{
		"":                      "was built without the web application",
		strings.Repeat("0", 64): "is damaged or belongs to another version",
	} {
		applicationDigest = digest
		if err := kernel.Start(component(), nil).Wait(); err == nil || !strings.Contains(err.Error(), expected) {
			t.Errorf("with the digest %q the unit ends with %v", digest, err)
		}
	}
}
