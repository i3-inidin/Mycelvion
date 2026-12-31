// Tests of calls from outside the platform.

package server_test

import (
	"context"
	"crypto/tls"
	_ "embed"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

//go:embed testdata/k09.push.v1.json
var pushContract []byte

// stranger returns the connection of somebody without a certificate.
func (c *component) stranger() *http.Transport {
	transport := c.installation.Identity("k07").Transport("k09")
	transport.TLSClientConfig.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return &tls.Certificate{}, nil
	}
	return transport
}

// push sends a note without a certificate and returns the status.
func (c *component) push(proof, body string) int {
	c.t.Helper()
	return c.send(proof, body).StatusCode
}

// send sends a note without a certificate and returns the answer without its body.
func (c *component) send(proof, body string) *http.Response {
	c.t.Helper()
	request, err := http.NewRequestWithContext(c.t.Context(), http.MethodPost, c.address+"/v1/push",
		strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", proof)
	transport := c.stranger()
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = response.Body.Close()
	return response
}

// pushed serves only what is called from outside, by somebody who shows "the right proof".
func pushed(t *testing.T, change func(*server.Settings)) *component {
	return start(t, func(settings *server.Settings) {
		settings.Provided = []server.Provided{{
			Contract: contract.MustLoad(pushContract),
			Handlers: server.Handlers{
				"pushNote": func(_ context.Context, request *server.Request) (*server.Answer, error) {
					if request.Call.Purpose != "system.push" || request.Call.Run == "" {
						return nil, errors.New("the call has lost its context")
					}
					return server.Empty(http.StatusNoContent), nil
				},
			},
			Outside: func(request *http.Request) (callctx.Call, error) {
				if request.Header.Get("Authorization") != "the right proof" {
					return callctx.Call{}, errors.New("no proof")
				}
				call := callctx.NewCall("system.push")
				call.Caller = "a system outside"
				return call, nil
			},
		}}
		if change != nil {
			change(settings)
		}
	})
}

func TestTheUnitKnowsWhoCallsFromOutside(t *testing.T) {
	kept := &recorder{}
	running := pushed(t, func(settings *server.Settings) { settings.Recorder = kept })
	for _, each := range []struct {
		name, proof, body string
		status            int
		caller, code      string
	}{
		{"with its proof", "the right proof", `{"text":"a"}`, http.StatusNoContent, "a system outside", ""},
		// The caller is checked first, so a stranger learns nothing about what is wrong with a request.
		{"without", "", `{"more":1}`, http.StatusForbidden, "", "k09.forbidden.identity"},
		{"outside the contract", "the right proof", `{"more":1}`, http.StatusBadRequest, "a system outside",
			"k09.invalid.request"},
	} {
		if status := running.push(each.proof, each.body); status != each.status {
			t.Errorf("%s: status %d", each.name, status)
		}
		if record := <-running.records; record.Caller != each.caller || record.Code != each.code {
			t.Errorf("%s: the record says %q with %q", each.name, record.Caller, record.Code)
		}
	}
	if len(kept.refusals) != 0 {
		t.Errorf("strangers fill the evidence chain: %+v", kept.refusals)
	}
}

func TestTheUnitSaysWhatACallerFromOutsideHasToDo(t *testing.T) {
	kept := &recorder{}
	running := pushed(t, func(settings *server.Settings) {
		settings.Recorder = kept
		settings.Provided[0].Outside = func(*http.Request) (callctx.Call, error) {
			return callctx.NewCall("system.push"), settings.Catalogue.New("unavailable.overloaded")
		}
	})
	if status := running.push("", `{"text":"a"}`); status != http.StatusTooManyRequests {
		t.Errorf("status %d", status)
	}
	if record := <-running.records; record.Code != "k09.unavailable.overloaded" || record.Run == "" {
		t.Errorf("the record says %q in the run %q", record.Code, record.Run)
	}
	if len(kept.refusals) != 0 {
		t.Errorf("recorded %+v", kept.refusals)
	}
}

func TestACallerFromOutsideLearnsTheRun(t *testing.T) {
	running := pushed(t, nil)
	for _, proof := range []string{"the right proof", "none"} {
		answer := running.send(proof, `{"text":"a"}`)
		if record := <-running.records; answer.Header.Get(callctx.HeaderRun) != record.Run {
			t.Errorf("%s: the answer does not name the run %q", proof, record.Run)
		}
	}
}

func TestAHandlerCanGoOnWithAnEarlierRun(t *testing.T) {
	kept, earlier, refuse := &recorder{}, wire.NewID(), false
	running := pushed(t, func(settings *server.Settings) {
		settings.Recorder = kept
		settings.Provided[0].Handlers["pushNote"] = func(context.Context, *server.Request) (*server.Answer, error) {
			if !refuse {
				return &server.Answer{Status: http.StatusNoContent, Run: earlier}, nil
			}
			failure := settings.Catalogue.New("forbidden.denied")
			failure.Run = earlier
			return nil, failure
		}
	})
	for _, refuse = range []bool{false, true} {
		answer := running.send("the right proof", `{"text":"a"}`)
		if record := <-running.records; record.Run != string(earlier) {
			t.Errorf("refused %t: the record has the run %q", refuse, record.Run)
		}
		if named := answer.Header.Get(callctx.HeaderRun); named != string(earlier) {
			t.Errorf("refused %t: the answer names %q", refuse, named)
		}
	}
	if len(kept.runs) != 1 || kept.runs[0] != earlier {
		t.Errorf("the evidence has the runs %q", kept.runs)
	}
}

func TestAHaltStopsCallsFromOutside(t *testing.T) {
	running := pushed(t, func(settings *server.Settings) { settings.Gate = halted{settings.Catalogue} })
	if status := running.push("the right proof", `{"text":"a"}`); status != http.StatusServiceUnavailable {
		t.Errorf("status %d", status)
	}
}

func TestWithoutAnAnswerNobodyCallsFromOutside(t *testing.T) {
	running := start(t, func(settings *server.Settings) {
		settings.Provided = append(settings.Provided, server.Provided{Contract: contract.MustLoad(pushContract)})
	})
	if status := running.push("the right proof", `{"text":"a"}`); status != http.StatusForbidden {
		t.Errorf("status %d", status)
	}
}
