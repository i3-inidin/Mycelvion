package config

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// chosen is a part of the document, by the names of the contract.
type chosen = map[string]any

// parse reads a configuration in which an operator has chosen something about time stamps.
func parse(t *testing.T, timeStamps chosen) (Stamps, error) {
	t.Helper()
	made, err := Parse(written(t, chosen{"time_stamps": timeStamps}))
	return made.Stamps, err
}

// written returns a document as text.
func written(t *testing.T, document chosen) []byte {
	t.Helper()
	text, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// plain is a list of authorities without TLS.
func plain(addresses ...string) []chosen {
	list := make([]chosen, len(addresses))
	for index, address := range addresses {
		list[index] = chosen{"address": address}
	}
	return list
}

func TestAnInstallationCanBeWithoutTimeStamps(t *testing.T) {
	made, err := Parse([]byte("{}"))
	if err != nil || len(made.Stamps.Authorities) != 0 || made.Stamps.Trusted != nil ||
		made.Stamps.Interval != 15*time.Minute || len(made.Known) != 0 {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestAuthoritiesAreAskedInTheirOrder(t *testing.T) {
	certificate := string(timestamptest.New(t).Trusted)
	made, err := parse(t, chosen{
		"authorities": []chosen{
			{"address": "http://stamps.example/tsa"},
			{"address": "https://other.example:8443", "trust_anchor": certificate},
		},
		"certificates": certificate, "interval_minutes": 5,
	})
	if err != nil || made.Trusted == nil || made.Interval != 5*time.Minute || len(made.Authorities) != 2 {
		t.Fatalf("%+v, %v", made, err)
	}
	first, second := made.Authorities[0], made.Authorities[1]
	if first.Address.String() != "http://stamps.example/tsa" || first.Anchor != nil ||
		second.Address.Hostname() != "other.example" || second.Anchor == nil {
		t.Errorf("%+v, then %+v", first, second)
	}
}

func TestAWrongConfigurationEndsTheStart(t *testing.T) {
	certificate := string(timestamptest.New(t).Trusted)
	const unread = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	one := plain("http://stamps.example")
	for name, wrong := range map[string]chosen{
		"nobody":              {"authorities": plain(), "certificates": certificate},
		"a third one":         {"authorities": plain("http://a", "http://b", "http://c"), "certificates": certificate},
		"no scheme":           {"authorities": plain("stamps.example"), "certificates": certificate},
		"another protocol":    {"authorities": plain("ftp://stamps.example"), "certificates": certificate},
		"no host":             {"authorities": plain("http:///tsa"), "certificates": certificate},
		"a user":              {"authorities": plain("http://somebody@stamps.example"), "certificates": certificate},
		"a long name":         {"authorities": plain("http://" + strings.Repeat("a", 65)), "certificates": certificate},
		"a broken path":       {"authorities": plain("http://stamps.example/%zz"), "certificates": certificate},
		"TLS without anchor":  {"authorities": plain("https://stamps.example"), "certificates": certificate},
		"no certificates":     {"authorities": one},
		"text instead":        {"authorities": one, "certificates": "of the trusted list"},
		"unread certificates": {"authorities": one, "certificates": unread},
		"too often":           {"authorities": one, "certificates": certificate, "interval_minutes": 1},
		"too seldom":          {"authorities": one, "certificates": certificate, "interval_minutes": 61},
		"something unknown":   {"authorities": one, "certificates": certificate, "retries": 3},
		"an anchor without TLS": {"certificates": certificate, "authorities": []chosen{
			{"address": "http://stamps.example", "trust_anchor": certificate},
		}},
		"an unread anchor": {"certificates": certificate, "authorities": []chosen{
			{"address": "https://stamps.example", "trust_anchor": unread},
		}},
	} {
		if made, err := parse(t, wrong); err == nil {
			t.Errorf("%s: %+v", name, made)
		}
	}
}

// The test installation puts certificates that exist only there in the place of a name for them.
func TestTheConfigurationOfTheTestInstallation(t *testing.T) {
	text, err := os.ReadFile("../../tests/configuration.json")
	if err != nil {
		t.Fatal(err)
	}
	const unknown = "-----BEGIN CERTIFICATE-----\nof the outside world of the stand\n-----END CERTIFICATE-----\n"
	before, errBefore := json.Marshal(unknown)
	after, errAfter := json.Marshal(string(timestamptest.New(t).Trusted))
	if errBefore != nil || errAfter != nil {
		t.Fatal(errBefore, errAfter)
	}
	made, err := Parse(bytes.ReplaceAll(text, before, after))
	if err != nil || len(made.Stamps.Authorities) != 1 || made.Stamps.Authorities[0].Anchor == nil ||
		made.Stamps.Authorities[0].Address.String() != "https://tsa.example.org/" {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestTheDocumentIsInAFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(name, []byte(`{"time_stamps": null}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, expected := range map[string]string{
		"": "CONFIGURATION_FILE is not set", name + ".old": "CONFIGURATION_FILE names a file", name: "configuration: ",
	} {
		_, err := Read(config.New("k13", func(asked string) (string, bool) {
			return file, asked == "MYCELVION_K13_CONFIGURATION_FILE"
		}))
		if err == nil || !strings.Contains(err.Error(), expected) {
			t.Errorf("%q: %v", file, err)
		}
	}
}
