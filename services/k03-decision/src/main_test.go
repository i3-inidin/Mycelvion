package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"},
		// Decisions look at the halt state themselves, and whoever starts needs the catalogues.
		DuringHalt: []string{"decide", "decideBatch", "getCatalogues"},
	})
}
