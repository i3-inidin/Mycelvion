package main

import (
	"maps"
	"os"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/api"
)

// alone are the settings of a unit without the event transport and the feature switches, which must not stop
// it.
var alone = map[string]string{
	"EVENTS_ADDRESS": "127.0.0.1:1", "K18_FEATURES_ADDRESS": "https://127.0.0.1:1",
}

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// The unit keeps its contracts, whether an operation is built or not, and whether it has sandboxes or not.
func TestContracts(t *testing.T) {
	for name, component := range map[string]contracttest.Unit{
		"without sandboxes": {Component: component()},
		"with sandboxes":    {Component: componentWith(newRooms())},
	} {
		t.Run(name, func(t *testing.T) {
			component.Settings = storetest.Settings(t, servicetest.New(t))
			maps.Copy(component.Settings, alone)
			component.DuringHalt = api.DuringHalt
			contracttest.Check(t, component)
		})
	}
}
