package main

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
)

// The unit keeps its contracts, whether an operation is built or not. The event transport is not
// there, which must not stop the unit. Without a model in the catalogue nobody asks the neighbours.
func TestContracts(t *testing.T) {
	settings := map[string]string{"EVENTS_ADDRESS": "127.0.0.1:1", "CONFIGURATION_FILE": undecided(t)}
	for _, address := range []string{
		"K04_ADDRESS", "K16_ADDRESS", "K10_ADAPTER_ADDRESS", "K10_MASKING_ADDRESS",
	} {
		settings[address] = "https://127.0.0.1:1"
	}
	maps.Copy(settings, storetest.Settings(t, servicetest.New(t)))
	contracttest.Check(t, contracttest.Unit{Component: component(), Settings: settings})
}

// undecided returns the file of an operator who leaves everything in the configuration as it comes.
func undecided(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
