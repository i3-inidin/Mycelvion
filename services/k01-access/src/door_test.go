// The outer door of the unit, as people, their programs and the customer's IDM find it.

package main

import (
	"encoding/json/v2"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/api"
)

const person = "p-01h2xcejqtf2nbrexx3vqjhp41"

// entrance is a running unit with the browser of somebody outside.
type entrance struct {
	t       *testing.T
	kernel  *trusttest.Kernel
	unit    *trusttest.Unit
	outside *servicetest.Outside
	browser *http.Client
	// home is the address of the installation, as everybody outside knows it.
	home string
	// directory is the unit of K02 for the IDM, and assistant is K05, as the test wants them.
	directory, assistant *provider
	// behind has every component that answers people, by its number, K05 among them.
	behind map[string]*provider
	// area is the one that the application shows.
	area wire.Area
}

// enter runs the unit in an installation of its own. The settings go before those of the stand-ins.
func enter(t *testing.T, settings map[string]string) *entrance {
	t.Helper()
	return enterAt(t, trusttest.New(t), settings)
}

// enterAt does so in an installation that the test has prepared.
func enterAt(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *entrance {
	t.Helper()
	made := &entrance{t: t, kernel: kernel, home: kernel.Issuer.Address}
	all := made.surroundings()
	maps.Copy(all, settings)
	made.unit = kernel.Start(component(), all)
	made.anotherBrowser()
	return made
}

// surroundings plays everything around the unit and returns the settings with which it finds that. The
// event transport is not there, which must not stop it.
func (e *entrance) surroundings() map[string]string {
	e.t.Helper()
	e.outside = servicetest.NewOutside(e.t, "mycelvion.example.org")
	all := storetest.Settings(e.t, e.kernel.Installation)
	all["OUTSIDE_LISTEN"], all["OUTSIDE_CERTIFICATE_FILE"] = "127.0.0.1:0", e.outside.File
	all["EVENTS_ADDRESS"] = "127.0.0.1:1"
	e.directory, e.behind = play(e.t, e.kernel, "k02-directory", api.Directory), map[string]*provider{}
	all["K02_DIRECTORY_ADDRESS"] = e.directory.address
	for _, each := range api.Components {
		e.behind[each.Workload] = play(e.t, e.kernel, each.Workload, each.Contract)
		all[strings.ToUpper(each.Workload)+"_ADDRESS"] = e.behind[each.Workload].address
	}
	e.assistant = e.behind["k05"]
	return all
}

// anotherBrowser goes on with a browser in which nobody has signed in.
func (e *entrance) anotherBrowser() {
	e.t.Helper()
	e.area = ""
	e.browser = e.outside.Browser(e.unit.Log.Attribute(e.t, "outer door open", "address"))
}

// open lets the browser open an address from a page of K01, and returns the answer with its text.
func (e *entrance) open(method, path string) (*http.Response, string) {
	e.t.Helper()
	return e.send(method, path, "", "Sec-Fetch-Site", "same-origin")
}

// send lets the browser send a request with a JSON body, or none, and with pairs of a header and its
// value. Like the application it says for which area the request is meant, unless the test says something else.
func (e *entrance) send(method, path, body string, header ...string) (*http.Response, string) {
	e.t.Helper()
	request, err := http.NewRequestWithContext(e.t.Context(), method, e.home+path, strings.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if e.area != "" && strings.HasPrefix(path, "/api/v1/") {
		request.Header.Set(areaHeader, string(e.area))
	}
	for pair := range slices.Chunk(header, 2) {
		request.Header.Del(pair[0])
	}
	for pair := range slices.Chunk(header, 2) {
		request.Header.Add(pair[0], pair[1])
	}
	response, err := e.browser.Do(request)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	text, err := io.ReadAll(response.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	return response, string(text)
}

// push begins a sign-in at K02 as K01 does, and returns where the browser has to go.
func (e *entrance) push() string {
	e.t.Helper()
	form := url.Values{
		"response_type": {"code"}, "client_id": {"s-k01"}, "redirect_uri": {e.home + "/signed-in"},
		"scope": {"openid"}, "state": {"state-of-k01"}, "dpop_jkt": {strings.Repeat("k", 43)},
		"code_challenge": {strings.Repeat("c", 43)}, "code_challenge_method": {"S256"},
	}
	var pushed struct {
		Address string `json:"request_uri"`
	}
	calls := e.kernel.Client("k01", tokens.Provider(e.kernel.Issuer.Address), nil)
	_, err := calls.Call(servicetest.Run(e.t), "pushAuthorization", client.Input{
		Raw: []byte(form.Encode()), MediaType: "application/x-www-form-urlencoded",
	}, &pushed)
	if err != nil {
		e.t.Fatal(err)
	}
	return "/v1/authorize?" + url.Values{"client_id": {"s-k01"}, "request_uri": {pushed.Address}}.Encode()
}

// K02 sends nobody on who brings another cookie than its own.
func TestABrowserGetsThroughK01ToK02(t *testing.T) {
	entrance := enter(t, nil)
	home, err := url.Parse(entrance.home)
	if err != nil {
		t.Fatal(err)
	}
	entrance.browser.Jar.SetCookies(home, []*http.Cookie{{
		Name: "__Host-k01-session", Value: "only-for-k01", Path: "/",
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode,
	}})
	entrance.kernel.Issuer.Visit(trusttest.Visitor{Person: person})
	response, _ := entrance.open(http.MethodGet, entrance.push())
	reached := response.Request.URL
	if reached.Path != "/signed-in" || reached.Query().Get("code") == "" {
		t.Errorf("the way of the browser ends at %s", reached)
	}
}

func TestK02SpeaksForItself(t *testing.T) {
	entrance := enter(t, nil)
	response, text := entrance.open(http.MethodGet, "/v1/authorize?client_id=s-k01&request_uri=nobody-knows-it")
	if response.StatusCode != http.StatusBadRequest || text != "The sign-in cannot go on here." {
		t.Errorf("status %d, %q", response.StatusCode, text)
	}
	response, _ = entrance.open(http.MethodGet, "/v1/client-keys")
	if response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "max-age=300" {
		t.Errorf("the IDM gets status %d with %v", response.StatusCode, response.Header)
	}
}

func TestAPersonLearnsWhenNobodyCanSignIn(t *testing.T) {
	entrance := enter(t, map[string]string{"K02_ADDRESS": "https://127.0.0.1:1"})
	response, text := entrance.open(http.MethodGet, "/v1/authorize?client_id=s-k01&request_uri=any")
	run := response.Header.Get(callctx.HeaderRun)
	if response.StatusCode != http.StatusServiceUnavailable || run == "" {
		t.Fatalf("status %d, run %q", response.StatusCode, run)
	}
	for _, expected := range []string{"Bitte versuchen Sie es später", "Please try again later", run} {
		if !strings.Contains(text, expected) {
			t.Errorf("the person does not read %q in\n%s", expected, text)
		}
	}
}

func TestAStrangerLearnsOnlyHowToGoOn(t *testing.T) {
	entrance := enter(t, nil)
	for _, operation := range slices.Concat(api.API.Operations(), api.Web.Operations()) {
		if operation.Callers() == contract.Anonymous {
			continue
		}
		request, err := sample.NewRequest(operation)
		if err != nil {
			t.Fatal(err)
		}
		target, err := operation.URL(request.Path, request.Query)
		if err != nil {
			t.Fatal(err)
		}
		response, text := entrance.open(operation.Method, target)
		var learned map[string]any
		if err := json.Unmarshal([]byte(text), &learned); err != nil {
			t.Fatalf("%s answers %q: %v", operation.ID, text, err)
		}
		if response.StatusCode != http.StatusUnauthorized || learned["code"] != "k01.forbidden.signed_out" {
			t.Errorf("%s: status %d, %v", operation.ID, response.StatusCode, learned)
		}
		if response.Header.Get(callctx.HeaderRun) == "" || response.Header.Get("Strict-Transport-Security") == "" {
			t.Errorf("%s answers with the headers %v", operation.ID, response.Header)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("strangers have filled the evidence chain with %d entries", len(written))
	}
}
