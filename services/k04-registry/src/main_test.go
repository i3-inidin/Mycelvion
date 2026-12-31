package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not. K08 and the event transport are not
// there, which must not stop the unit.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"], settings["K08_ADDRESS"] = "127.0.0.1:1", "https://127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings, NoHalts: true})
}
