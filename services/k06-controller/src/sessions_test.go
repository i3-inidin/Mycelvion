// Tests of what the unit refuses although nothing else of a session is built: front agents while the
// operator has them switched off (K06 LLD 2, step 2).

package main

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-features/featurestest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/trial"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/api"
)

const (
	off = "k06.forbidden.feature_off"
	// passed is what every start gets that is not refused before.
	passed = "k06.unavailable.not_built"

	patience = 20 * time.Second
)

// start tries to start a session in an area as a workload and returns the code of the refusal. The unit
// looks at the certificate and at the area, so it does not matter that the token names no front agent.
// Without an area the workload calls on its own account.
func start(t *testing.T, kernel *trusttest.Kernel, address, workload string, area wire.Area) string {
	t.Helper()
	operation, _ := api.Runtime.Operation("startSession")
	claims := callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41", Area: area}
	calls := kernel.Client(workload, client.Provider{Workload: "k06", Address: address, Contract: api.Runtime},
		kernel.Issuer.Session(claims))
	call := callctx.NewCall("act-on-behalf")
	if area != "" {
		call.Token = &claims
	}
	ctx, cancel := callctx.With(t.Context(), call)
	defer cancel()
	refused, err := trial.Call(ctx, calls, operation)
	if err != nil || refused == nil {
		t.Fatalf("a session of %s starts: %v", workload, err)
	}
	return refused.Code
}

func TestFrontAgentsNeedTheirFeature(t *testing.T) {
	kernel := trusttest.New(t)
	switches := featurestest.New(t, kernel.Installation)
	switches.On("front.agents", "front")
	settings := storetest.Settings(t, kernel.Installation)
	maps.Copy(settings, switches.Settings())
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	address := kernel.Start(component(), settings).Address()
	for end := time.Now().Add(patience); start(t, kernel, address, "k01-front", "front") != passed; {
		if time.Now().After(end) {
			t.Fatal("front agents do not start although their feature is on")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, workload := range []string{"k01-front", "k01-voice"} {
		if code := start(t, kernel, address, workload, "sales"); code != off {
			t.Errorf("a front agent of %s in an area without the feature: %s", workload, code)
		}
	}
	if code := start(t, kernel, address, "k01", "sales"); code != passed {
		t.Errorf("the agent of an employee: %s", code)
	}
	if code := start(t, kernel, address, "k01-front", ""); code != passed {
		t.Errorf("a front agent whose area nobody has read: %s", code)
	}
}
