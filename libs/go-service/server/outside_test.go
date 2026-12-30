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
)

//go:embed testdata/k09.push.v1.json
var pushContract []byte

// push sends a note without a certificate and returns the status.
func (c *component) push(proof, body string) int {
	c.t.Helper()
	request, err := http.NewRequestWithContext(c.t.Context(), http.MethodPost, c.address+"/v1/push",
		strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", proof)
	transport := c.installation.Identity("k07").Transport("k09")
	transport.TLSClientConfig.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		return &tls.Certificate{}, nil
	}
	defer transport.CloseIdleConnections()
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = response.Body.Close()
	return response.StatusCode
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
