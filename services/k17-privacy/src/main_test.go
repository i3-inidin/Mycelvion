// The unit keeps its contracts, whether an operation is built or not.

package main

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The event transport is not there, which must not stop the unit.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"] = "127.0.0.1:1"
	for _, each := range []string{"K01", "K05", "K09", "K10", "K12", "K13_CHECKPOINT", "K16", "K21"} {
		settings[each+"_ADDRESS"] = "https://127.0.0.1:1"
	}
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings, NoHalts: true})
}
