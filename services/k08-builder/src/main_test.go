package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/tests/standin"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not there, which
// must not stop the unit. Without K04 nobody would know who may see anything, and without K06 nothing is tested.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{
		Component: component(), Settings: settings, NoHalts: true,
		Neighbours: func(kernel *trusttest.Kernel) map[string]string {
			_, address := newDirectory(t, kernel)
			return map[string]string{
				"K04_ADDRESS": address, "K06_ADDRESS": standin.StartRuntime(t, kernel).Address,
				"K10_ADDRESS": standin.StartJudge(t, kernel).Address,
				"K21_ADDRESS": standin.StartReports(t, kernel).Address,
			}
		},
	})
}
