package containers

import (
	"encoding/json/v2"
	"os"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

// composed returns the containers of a stand with the units of the repository.
func composed(t *testing.T, change func(units *installation.Installation)) file {
	t.Helper()
	units, err := installation.Load(os.DirFS("../../../.."))
	if err != nil {
		t.Fatal(err)
	}
	change(units)
	text, err := New(units, "/stand", "test", []string{"k01"}).composeFile()
	if err != nil {
		t.Fatal(err)
	}
	var content file
	if err := json.Unmarshal(text, &content); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestEveryContainerIsShutIn(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		for index := range units.Units {
			if units.Units[index].Workload == "k10" {
				units.Units[index].Outside = "model providers"
			}
		}
	})
	if !content.Networks[platform].Internal {
		t.Error("the network of the platform has a way to the outside")
	}
	addresses := map[string]string{}
	for name, each := range content.Services {
		if !each.ReadOnly || len(each.Dropped) != 1 || each.Dropped[0] != "ALL" || len(each.Security) == 0 {
			t.Errorf("%s has rights: %+v", name, each)
		}
		if _, reaches := each.Networks[outside]; reaches != (name == "k10") {
			t.Errorf("%s reaches the outside: %v", name, reaches)
		}
		address := each.Networks[platform].Address
		if other, taken := addresses[address]; taken {
			t.Errorf("%s and %s have the address %s", name, other, address)
		}
		addresses[address] = name
	}
}

func TestUnitGetsWhatItsDescriptionSays(t *testing.T) {
	content := composed(t, func(units *installation.Installation) {
		for index := range units.Units {
			units.Units[index].Database = units.Units[index].Workload == "k09-ingest"
		}
	})
	ingest := content.Services["k09-ingest"]
	for setting, value := range map[string]string{
		"MYCELVION_K09_INSTALLATION":      "test",
		"MYCELVION_K09_K22_ADDRESS":       "https://k22:8443",
		"MYCELVION_K09_K13_ADDRESS":       "https://k13:8443",
		"MYCELVION_K09_ISSUER":            "https://k02:8443",
		"MYCELVION_K09_EVENTS_ADDRESS":    "k18-nats:4222",
		"MYCELVION_K09_DATABASE_ADDRESS":  "k18-database:5432",
		"MYCELVION_K09_DATABASE_NAME":     "k09_ingest",
		"MYCELVION_K09_K03_ADDRESS":       "",
		"MYCELVION_K09_DATABASE_PASSWORD": "",
	} {
		if got := ingest.Environment[setting]; got != value {
			t.Errorf("%s is %q, not %q", setting, got, value)
		}
	}
	for _, each := range ingest.Volumes {
		if !strings.HasSuffix(each.Source, "/k09-ingest") {
			t.Errorf("the unit sees %s", each.Source)
		}
	}
	if _, has := content.Services["k05"].Environment["MYCELVION_K05_DATABASE_NAME"]; has {
		t.Error("a unit without a database has settings for one")
	}
}
