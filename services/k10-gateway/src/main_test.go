package main

import (
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit. Without a model in the catalogue nobody asks the neighbours.
func TestContracts(t *testing.T) {
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	for _, address := range []string{"K04_ADDRESS", "K16_ADDRESS", "K10_ADAPTER_ADDRESS"} {
		settings[address] = "https://127.0.0.1:1"
	}
	maps.Copy(settings, storetest.Settings(t, servicetest.New(t)))
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}
