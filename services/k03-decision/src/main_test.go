package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit.
func TestContracts(t *testing.T) {
	kernel := trusttest.New(t)
	settings := storetest.Settings(t, kernel.Installation)
	_, settings["FACTS_ADDRESS"] = newDirectory(t, kernel)
	_, settings["K04_ADDRESS"] = newRegister(t, kernel)
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  settings,
		// Decisions look at the halt state themselves, and whoever starts needs the catalogues.
		DuringHalt: []string{"decide", "decideBatch", "getCatalogues"},
	})
}
