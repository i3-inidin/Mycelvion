package main

import (
	"maps"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts. The event transport and the store for originals are not there, which
// must not stop the unit.
func TestContracts(t *testing.T) {
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"}
	maps.Copy(settings, storetest.Settings(t, servicetest.New(t)))
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}
