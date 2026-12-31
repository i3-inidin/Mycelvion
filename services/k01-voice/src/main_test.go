package main

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k01-voice/src/api"
)

// withoutEvents are the settings of a unit whose event transport is not there, which must not stop it.
var withoutEvents = map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}

// The unit keeps its contracts, whether an operation is built or not.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: withoutEvents})
}

// The token of an administrator counts only when the unit for the organisation's people passes it on.
func TestNobodyFromOutsideAdministersLines(t *testing.T) {
	kernel := trusttest.New(t)
	provider := client.Provider{
		Workload: "k01-voice", Address: kernel.Start(component(), withoutEvents).Address(), Contract: api.VoiceLines,
	}
	administrator := kernel.Issuer.Session(callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41"})
	for workload, expected := range map[string]string{
		"k01":           "k01.unavailable.not_built",
		"k01-front":     "k01.forbidden.edge",
		"k01-voice":     "k01.forbidden.edge",
		"k01-voice-sip": "k01.forbidden.edge",
	} {
		calls := kernel.Client(workload, provider, administrator)
		for _, operation := range api.VoiceLines.Operations() {
			failure, err := trial.Call(servicetest.Run(t), calls, operation)
			if err != nil || failure == nil || failure.Code != expected {
				t.Errorf("%s as %s: %v, %v", operation.ID, workload, failure, err)
			}
		}
	}
}

// An adapter that offers a call learns that nobody answers it yet.
func TestNoCallIsTaken(t *testing.T) {
	kernel := trusttest.New(t)
	address := kernel.Start(component(), withoutEvents).Address()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address+"/voice/v1/calls", nil)
	if err != nil {
		t.Fatal(err)
	}
	way := kernel.Identity("k01-voice-sip").Transport("k01-voice")
	defer way.CloseIdleConnections()
	response, err := way.RoundTrip(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var refusal struct {
		Code string `json:"code"`
	}
	err = json.UnmarshalRead(response.Body, &refusal)
	if err != nil || response.StatusCode != http.StatusNotImplemented || refusal.Code != "k01.unavailable.not_built" {
		t.Errorf("status %d, %+v, %v", response.StatusCode, refusal, err)
	}
}
