package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// read reads settings that are given without their prefix.
func read(settings map[string]string) (Stamps, error) {
	reader := config.New("k13", func(name string) (string, bool) {
		value, found := settings[strings.TrimPrefix(name, "MYCELVION_K13_")]
		return value, found
	})
	made, err := Read(reader)
	if err != nil {
		return made, err
	}
	return made, reader.Err()
}

// certificates writes certificates into a file and returns its name.
func certificates(t *testing.T, text []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "authorities.pem")
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAnInstallationCanBeWithoutTimeStamps(t *testing.T) {
	made, err := read(nil)
	if err != nil || len(made.Addresses) != 0 || made.Trusted != nil || made.Interval != 15*time.Minute {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestAuthoritiesAreAskedInTheirOrder(t *testing.T) {
	made, err := read(map[string]string{
		"TIMESTAMP_ADDRESS":          "http://stamps.example/tsa",
		"TIMESTAMP_SECOND_ADDRESS":   "https://other.example:8443",
		"TIMESTAMP_AUTHORITIES_FILE": certificates(t, timestamptest.New(t).Trusted),
		"TIMESTAMP_INTERVAL":         "5m",
	})
	if err != nil || made.Trusted == nil || made.Interval != 5*time.Minute || len(made.Addresses) != 2 ||
		made.Addresses[0].String() != "http://stamps.example/tsa" || made.Addresses[1].Hostname() != "other.example" {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestWrongSettingsEndTheStart(t *testing.T) {
	trusted := certificates(t, timestamptest.New(t).Trusted)
	for name, settings := range map[string]map[string]string{
		"no scheme":        {"TIMESTAMP_ADDRESS": "stamps.example"},
		"another protocol": {"TIMESTAMP_ADDRESS": "ftp://stamps.example"},
		"no host":          {"TIMESTAMP_ADDRESS": "http:///tsa"},
		"a user":           {"TIMESTAMP_ADDRESS": "http://somebody@stamps.example"},
		"a long name":      {"TIMESTAMP_ADDRESS": "http://" + strings.Repeat("a", 65)},
		"the second":       {"TIMESTAMP_SECOND_ADDRESS": "stamps.example"},
		"no certificates":  {"TIMESTAMP_ADDRESS": "http://stamps.example"},
		"no such file": {
			"TIMESTAMP_ADDRESS": "http://stamps.example", "TIMESTAMP_AUTHORITIES_FILE": trusted + ".old",
		},
		"an empty file": {
			"TIMESTAMP_ADDRESS": "http://stamps.example", "TIMESTAMP_AUTHORITIES_FILE": certificates(t, nil),
		},
		"too often":  {"TIMESTAMP_INTERVAL": "1m"},
		"too seldom": {"TIMESTAMP_INTERVAL": "2h"},
	} {
		if _, set := settings["TIMESTAMP_AUTHORITIES_FILE"]; !set && name != "no certificates" {
			settings["TIMESTAMP_AUTHORITIES_FILE"] = trusted
		}
		if made, err := read(settings); err == nil || !strings.Contains(err.Error(), "TIMESTAMP_") {
			t.Errorf("%s: %+v, %v", name, made, err)
		}
	}
}
