package main

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/api"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit. Nobody asks K16, because no request comes with a decision of K11.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"], settings["K16_ADDRESS"] = "127.0.0.1:1", "https://127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{
		Component: component(), Settings: settings, DuringHalt: api.DuringHalt,
	})
}
