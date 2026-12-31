package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/engine/enginetest"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit. Without K04 nobody would know which workflows there are.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(),
		Settings:  map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1"},
		Neighbours: func(kernel *trusttest.Kernel) map[string]string {
			settings := enginetest.Start(t, kernel.Installation).Settings
			_, settings["K04_ADDRESS"] = newDirectory(t, kernel)
			return settings
		},
	})
}
