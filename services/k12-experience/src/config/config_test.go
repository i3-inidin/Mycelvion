package config_test

import (
	"testing"

	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/config"
)

// read reads the given settings, by their names without the prefix.
func read(values map[string]string) (config.Config, error) {
	reader := settings.New("k12", func(name string) (string, bool) {
		value, found := values[name[len("MYCELVION_K12_"):]]
		return value, found
	})
	made := config.Read(reader)
	return made, reader.Err()
}

func TestSettings(t *testing.T) {
	made, err := read(map[string]string{
		"K02_ADDRESS": "https://k02", "K09_ADDRESS": "https://k09", "K17_ADDRESS": "https://k17",
	})
	if err != nil || made.Knowledge != "https://k09" || made.Privacy != "https://k17" ||
		made.Facts != "https://k02" || made.Least != 5 {
		t.Errorf("standard settings: %+v, %v", made, err)
	}
	made, err = read(map[string]string{
		"K02_ADDRESS": "https://k02", "FACTS_ADDRESS": "https://directory", "K09_ADDRESS": "https://k09",
		"K17_ADDRESS": "https://k17", "REPORT_PEOPLE": "10",
	})
	if err != nil || made.Facts != "https://directory" || made.Least != 10 {
		t.Errorf("own settings: %+v, %v", made, err)
	}
}

// A wrong setting ends the start: the unit does not choose another value by itself.
func TestWrongSettings(t *testing.T) {
	for name, value := range map[string]string{
		"K02_ADDRESS": "", "FACTS_ADDRESS": "k02", "K09_ADDRESS": "k09", "K17_ADDRESS": "", "REPORT_PEOPLE": "4",
	} {
		values := map[string]string{
			"K02_ADDRESS": "https://k02", "K09_ADDRESS": "https://k09", "K17_ADDRESS": "https://k17",
		}
		values[name] = value
		if _, err := read(values); err == nil {
			t.Errorf("%s=%q is accepted", name, value)
		}
	}
}
