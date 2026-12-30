// Tests that every faulty setting is reported, by name and without its value.

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reader(values map[string]string) *Reader {
	return New("k13", func(name string) (string, bool) {
		value, found := values[name]
		return value, found
	})
}

func TestSettingsAreRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input")
	if err := os.WriteFile(path, []byte("one use"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := reader(map[string]string{
		"MYCELVION_K13_K22_ADDRESS": "https://k22:8443/",
		"MYCELVION_K13_INTERVAL":    "90s",
		"MYCELVION_K13_BATCH":       "250",
		"MYCELVION_K13_PROFILE":     "development",
		"MYCELVION_K13_INPUT":       path,
		"MYCELVION_K13_ENDPOINT":    "database:5432",
	})
	if got := settings.Address("K22_ADDRESS"); got != "https://k22:8443" {
		t.Errorf("address %q", got)
	}
	if got := settings.Endpoint("ENDPOINT"); got != "database:5432" {
		t.Errorf("endpoint %q", got)
	}
	if got := settings.Duration("INTERVAL", time.Minute, time.Second, time.Hour); got != 90*time.Second {
		t.Errorf("interval %s", got)
	}
	if got := settings.Number("BATCH", 500, 1, 500); got != 250 {
		t.Errorf("batch %d", got)
	}
	if got := settings.Number("OTHER", 7, 1, 10); got != 7 {
		t.Errorf("default %d", got)
	}
	if got := settings.Choice("PROFILE", "development", "small"); got != "development" {
		t.Errorf("profile %q", got)
	}
	if got := settings.File("INPUT"); string(got) != "one use" {
		t.Errorf("file content %q", got)
	}
	if got := settings.Optional("LISTEN", ":8443"); got != ":8443" {
		t.Errorf("listen address %q", got)
	}
	if err := settings.Err(); err != nil {
		t.Error(err)
	}
}

func TestEveryFaultIsReportedWithoutItsValue(t *testing.T) {
	settings := reader(map[string]string{
		"MYCELVION_K13_K22_ADDRESS": "http://hidden-host",
		"MYCELVION_K13_INTERVAL":    "hidden",
		"MYCELVION_K13_BATCH":       "900",
		"MYCELVION_K13_PROFILE":     "hidden",
		"MYCELVION_K13_INPUT":       "/no/hidden/here",
		"MYCELVION_K13_ENDPOINT":    "hidden-host",
	})
	settings.Text("INSTALLATION")
	settings.Address("K22_ADDRESS")
	settings.Duration("INTERVAL", time.Minute, time.Second, time.Hour)
	settings.Number("BATCH", 500, 1, 500)
	settings.Choice("PROFILE", "development", "small")
	settings.File("INPUT")
	settings.Endpoint("ENDPOINT")
	err := settings.Err()
	if err == nil {
		t.Fatal("faulty settings are accepted")
	}
	for _, name := range []string{
		"INSTALLATION", "K22_ADDRESS", "INTERVAL", "BATCH", "PROFILE", "INPUT", "ENDPOINT",
	} {
		if !strings.Contains(err.Error(), "MYCELVION_K13_"+name) {
			t.Errorf("%s is not reported", name)
		}
	}
	if strings.Contains(err.Error(), "hidden") {
		t.Errorf("the report holds a value: %v", err)
	}
}
