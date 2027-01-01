package main

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// configuration is what the operator of the test installation has connected.
const configuration = "../tests/configuration.json"

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The unit keeps its contracts, whether an operation is built or not. The event transport is not there, which
// must not stop the unit. Nobody asks K04, K16, K19 and the adapters, because no request comes with the token of a
// step.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"], settings["CONFIGURATION_FILE"] = "127.0.0.1:1", configuration
	for _, neighbour := range []string{
		"K04_ADDRESS", "K16_ADDRESS", "K19_ADDRESS", "K11_ADAPTER_REST_ADDRESS", "K11_ADAPTER_SMTP_ADDRESS",
	} {
		settings[neighbour] = "https://127.0.0.1:1"
	}
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}
