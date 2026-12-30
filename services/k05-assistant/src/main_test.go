package main

import (
	"maps"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// nobody is an address where no component listens.
const nobody = "https://127.0.0.1:1"

// The unit keeps its contracts, whether an operation is built or not. The event transport and the
// components that it asks are not there, which must not stop the unit.
func TestContracts(t *testing.T) {
	settings := storetest.Settings(t, servicetest.New(t))
	maps.Copy(settings, map[string]string{
		"EVENTS_ADDRESS": "127.0.0.1:1", "K09_ADDRESS": nobody, "K10_ADDRESS": nobody, "K12_ADDRESS": nobody,
		"K17_ADDRESS": nobody,
	})
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}
