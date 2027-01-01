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
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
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
	for _, path := range []string{"/", conversation, "/messages", "/halts"} {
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
	if after := len(entrance.kernel.Chain.Entries("")); after != before {
		t.Errorf("strangers have filled the evidence chain with %d entries", after-before)
	}
}

func TestABrowserCanKeepTheFilesOfThePage(t *testing.T) {
	entrance := enter(t, nil)
	response, text := entrance.open(http.MethodGet, "/assets/app-A1.js")
	header := response.Header
	if response.StatusCode != http.StatusOK || text != script ||
		header.Get("Content-Type") != "text/javascript; charset=utf-8" ||
		header.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the script: status %d, %q, %v", response.StatusCode, text, header)
	}
}

// A browser that has the page of another version must ask again for its files, and must not keep a refusal.
func TestWhereNothingIsSomebodyFindsTheWayBack(t *testing.T) {
	entrance := enter(t, nil)
	for path, status := range map[string]int{
		"/assets/app-B2.js":  http.StatusNotFound,
		"/assets/index.html": http.StatusNotFound,
		"/conversations/one": http.StatusBadRequest,
		"/?a=%zz":            http.StatusBadRequest,
		"/?x=1;y=2":          http.StatusBadRequest,
		"/nowhere":           http.StatusNotFound,
		"/index.html":        http.StatusNotFound,
	} {
		response, text := entrance.asPerson(path)
		header := response.Header
		if response.StatusCode != status || header.Get("Content-Type") != "text/html; charset=utf-8" ||
			header.Get("Cache-Control") != "no-store" || header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: status %d, %v", path, response.StatusCode, header)
		}
		run := header.Get(callctx.HeaderRun)
		reference := "<code>" + run + "</code>"
		for _, expected := range []string{"This address is incomplete or wrong.", `<a href="/">`, reference} {
			if run == "" || !strings.Contains(text, expected) {
				t.Errorf("%s in the run %q does not say %s:\n%s", path, run, expected, text)
			}
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("strangers have filled the evidence chain with %d entries", len(written))
	}
}

func TestWhereNothingIsAProgramGetsAProblem(t *testing.T) {
	entrance := enter(t, nil)
	for _, each := range [][2]string{{http.MethodGet, "application/json"}, {http.MethodPost, "text/html"}} {
		response, text := entrance.send(each[0], "/nowhere", "", "Accept", each[1])
		if response.StatusCode != http.StatusNotFound || !strings.Contains(text, `"k01.invalid.not_found"`) ||
			response.Header.Get("Content-Type") != problem.ContentType || response.Header.Get(callctx.HeaderRun) == "" {
			t.Errorf("%s for %s: status %d, %v, %s", each[0], each[1], response.StatusCode, response.Header, text)
		}
	}
}

func TestTheBuildOfTheImageStopsWhereTheUnitWould(t *testing.T) {
	var report strings.Builder
	if code := examined(&report); code != 0 || report.Len() != 0 {
		t.Errorf("the right application: code %d, %s", code, report.String())
	}
	built := applicationDigest
	defer func() { applicationDigest = built }()
	applicationDigest = strings.Repeat("0", 64)
	if code := examined(&report); code == 0 || !strings.Contains(report.String(), "is damaged") {
		t.Errorf("another application: code %d, %s", code, report.String())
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
