// The outer door of the unit, as people and agents from outside the organisation find it.

package main

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-contract/sample"
	"github.com/i3-inidin/Mycelvion/libs/go-features/featurestest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-front/src/api"
)

const (
	host     = "front.example.org"
	off      = "k01.unavailable.not_offered"
	refused  = "k01.forbidden.identity"
	notBuilt = "k01.unavailable.not_built"

	patience = 40 * time.Second
)

// entrance is a running unit with somebody outside.
type entrance struct {
	t        *testing.T
	kernel   *trusttest.Kernel
	switches *featurestest.Switches
	unit     *trusttest.Unit
	browser  *http.Client
}

// enter runs the unit with front agents switched on in some areas. The event transport is not there, which
// must not stop the unit: it asks K18 again after a while.
func enter(t *testing.T, areas ...wire.Area) *entrance {
	t.Helper()
	kernel := trusttest.New(t)
	made := &entrance{t: t, kernel: kernel, switches: featurestest.New(t, kernel.Installation)}
	made.switches.On(api.Feature, areas...)
	outside := servicetest.NewOutside(t, host)
	settings := made.switches.Settings()
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	settings["OUTSIDE_LISTEN"], settings["OUTSIDE_CERTIFICATE_FILE"] = "127.0.0.1:0", outside.File
	made.unit = kernel.Start(component(), settings)
	made.unit.Address()
	made.browser = outside.Browser(made.unit.Log.Attribute(t, "outer door open", "address"))
	return made
}

// call sends a sample to an operation, with pairs of a header and its value, and returns the answer and
// the members of its problem.
func (e *entrance) call(operation *contract.Operation, header ...string) (*http.Response, map[string]any) {
	e.t.Helper()
	given, err := sample.NewRequest(operation)
	if err != nil {
		e.t.Fatal(err)
	}
	target, err := operation.URL(given.Path, given.Query)
	if err != nil {
		e.t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(
		e.t.Context(), operation.Method, "https://"+host+target, bytes.NewReader(given.Body))
	if err != nil {
		e.t.Fatal(err)
	}
	request.Header = given.Header
	if given.MediaType != "" {
		request.Header.Set("Content-Type", given.MediaType)
	}
	for at := 0; at < len(header); at += 2 {
		request.Header.Set(header[at], header[at+1])
	}
	response, err := e.browser.Do(request)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var members map[string]any
	if err := json.UnmarshalRead(response.Body, &members); err != nil {
		e.t.Fatal(err)
	}
	return response, members
}

// becomes waits until an operation answers with a code.
func (e *entrance) becomes(operation *contract.Operation, code string) {
	e.t.Helper()
	for end := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
		_, members := e.call(operation)
		if members["code"] == code {
			return
		}
		if time.Now().After(end) {
			e.t.Fatalf("%s still answers %v instead of %s", operation.ID, members["code"], code)
		}
	}
}

// operations returns everything that the unit offers outside.
func operations() []*contract.Operation {
	return append(api.External.Operations(), api.Verification.Operations()...)
}

func TestNothingIsOfferedUntilTheOperatorWantsIt(t *testing.T) {
	entrance := enter(t, "sales")
	for _, operation := range operations() {
		response, members := entrance.call(operation)
		if response.StatusCode != http.StatusServiceUnavailable || members["code"] != off {
			t.Errorf("%s: %d %v", operation.ID, response.StatusCode, members)
		}
	}
	if written := entrance.kernel.Chain.Entries(""); len(written) != 0 {
		t.Errorf("strangers have written %+v", written)
	}
}

func TestAnOfferSaysThatNothingIsBuilt(t *testing.T) {
	entrance := enter(t, "front")
	entrance.becomes(operations()[0], notBuilt)
	for _, operation := range operations() {
		before := len(entrance.kernel.Chain.Entries("system.refused"))
		response, members := entrance.call(operation)
		if response.StatusCode != http.StatusNotImplemented || members["code"] != notBuilt {
			t.Errorf("%s: %d %v", operation.ID, response.StatusCode, members)
		}
		if members["origin"] != nil || members["hops"] != nil || members["detail"] != nil {
			t.Errorf("%s tells about the inside: %v", operation.ID, members)
		}
		if header := response.Header; header.Get("Cache-Control") != "no-store" ||
			header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: the headers are %v", operation.ID, header)
		}
		written := entrance.kernel.Chain.Entries("system.refused")
		if len(written) != before+1 || written[before].Source != "k01-front" ||
			written[before].Purpose != "customer-service" || written[before].Principal != "" {
			t.Errorf("%s: the chain has %+v", operation.ID, written[before:])
		}
	}
	entrance.switches.Off(api.Feature, "front")
	entrance.becomes(operations()[0], off)
}

func TestNoTokenGetsAnybodyIn(t *testing.T) {
	entrance := enter(t, "front")
	entrance.becomes(operations()[0], notBuilt)
	employee := entrance.kernel.Issuer.Session(callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41"})
	token, _, err := employee.Token(t.Context(), callctx.NewCall("act-on-behalf"), "k01")
	if err != nil {
		t.Fatal(err)
	}
	before := len(entrance.kernel.Chain.Entries(""))
	for _, operation := range operations() {
		for _, header := range [][]string{
			{"Authorization", "Bearer " + token},
			{"Authorization", "DPoP " + token, "DPoP", "proof"},
			{"DPoP", "proof"},
		} {
			if response, members := entrance.call(operation, header...); members["code"] != refused {
				t.Errorf("%s with %s: %d %v", operation.ID, header[0], response.StatusCode, members)
			}
		}
	}
	if after := len(entrance.kernel.Chain.Entries("")); after != before {
		t.Errorf("tokens of others have written %d entries", after-before)
	}
}

func TestAHaltIsForThisDoorToo(t *testing.T) {
	entrance := enter(t, "front")
	entrance.becomes(operations()[0], notBuilt)
	entrance.kernel.Halts.Set(halt.Halt{Scope: halt.Installation})
	entrance.becomes(operations()[0], "k01.halted.halt")
}
