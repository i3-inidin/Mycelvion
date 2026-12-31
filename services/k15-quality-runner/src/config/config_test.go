package config_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/config"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// ofTheInstallation is the configuration of the test installation.
const ofTheInstallation = "../../tests/configuration.json"

func TestWhatAnInstallationLeavesOutIsThatOfTheProduct(t *testing.T) {
	read, err := config.Parse([]byte("{}"))
	if err != nil || !reflect.DeepEqual(read, config.Configuration{Nightly: time.Hour}) {
		t.Errorf("read was %+v, %v", read, err)
	}
}

func TestAnInstallationSaysWhenAndWhat(t *testing.T) {
	read, err := config.Parse([]byte(`{
		"nightly": "23:45", "launched": "2026-03-01",
		"test_sets": [{"name": "handbook", "version": "3", "area": "company", "cases": [{
			"name": "vacation", "question_class": "simple", "person": "employee", "question": "How many days?",
			"language": "en", "spaces": ["handbook"], "hidden_from": ["guest"],
			"expect": {"claims": [{"says": ["28 days"], "cites": ["Handbook"]}], "never": ["30 days"]}
		}]}]
	}`))
	want := config.Configuration{
		Nightly: 23*time.Hour + 45*time.Minute, Launched: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
		Sets: []testsets.Set{{Name: "handbook", Version: "3", Area: "company", Cases: []testsets.Case{{
			Name: "vacation", Class: testsets.Simple, Person: "employee", Question: "How many days?",
			Language: "en", Spaces: []string{"handbook"}, HiddenFrom: []string{"guest"},
			Expect: testsets.Expected{
				Claims: []testsets.Claim{{Says: []string{"28 days"}, Cites: []string{"Handbook"}}},
				Never:  []string{"30 days"},
			},
		}}}},
	}
	if err != nil || !reflect.DeepEqual(read, want) {
		t.Errorf("read was %+v, %v", read, err)
	}
}

func TestAConfigurationThatCannotWorkIsRefused(t *testing.T) {
	one := `{"name": "handbook", "version": "3", "area": "company", "cases": [{"name": "vacation",
		"question_class": "simple", "person": "employee", "question": "How many days?",
		"expect": {"abstains": ["no_evidence"]}}]}`
	for name, text := range map[string]string{
		"no document":            ``,
		"another field":          `{"daily": "01:00"}`,
		"no time of the day":     `{"nightly": "24:00"}`,
		"no day":                 `{"launched": "soon"}`,
		"two sets with one name": `{"test_sets": [` + one + `, ` + one + `]}`,
		"a reason nobody knows":  `{"test_sets": [` + strings.Replace(one, "no_evidence", "no_idea", 1) + `]}`,
	} {
		if read, err := config.Parse([]byte(text)); err == nil {
			t.Errorf("%s: read was %+v", name, read)
		}
	}
}

func TestTheConfigurationIsReadFromItsFile(t *testing.T) {
	reader := func(file string) *settings.Reader {
		return settings.New("k15", func(name string) (string, bool) {
			return file, name == "MYCELVION_K15_CONFIGURATION_FILE"
		})
	}
	read, err := config.Read(reader(ofTheInstallation))
	if err != nil || len(read.Sets) == 0 {
		t.Errorf("read was %+v, %v", read, err)
	}
	wrong := filepath.Join(t.TempDir(), "configuration.json")
	if err := os.WriteFile(wrong, []byte(`{"nightly": 1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{wrong, wrong + ".missing"} {
		if read, err := config.Read(reader(file)); err == nil {
			t.Errorf("read was %+v", read)
		}
	}
}
