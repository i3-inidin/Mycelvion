package main

import (
	"maps"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// alone are the settings of a unit without the event transport, K05 and the unit that signs checkpoints.
var alone = map[string]string{
	"EVENTS_ADDRESS": "127.0.0.1:1", "K05_ADDRESS": "https://127.0.0.1:1",
	"K13_CHECKPOINT_ADDRESS": "https://127.0.0.1:1", "CONFIGURATION_FILE": "../tests/configuration.json",
}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The unit keeps its contracts, whether an operation is built or not. What it needs only for its runs is
// not there, which must not stop it.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	maps.Copy(settings, alone)
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}
