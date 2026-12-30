package main

import (
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The unit keeps its contracts. The event transport and K17 are not there, which must not stop it.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	settings["EVENTS_ADDRESS"], settings["K17_ADDRESS"] = "127.0.0.1:1", "https://127.0.0.1:1"
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings, NoHalts: true})
}
