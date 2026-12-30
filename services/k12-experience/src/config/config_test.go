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
	made, err := read(map[string]string{"K09_ADDRESS": "https://k09"})
	if err != nil || made.Knowledge != "https://k09" || made.Least != 5 {
		t.Errorf("standard settings: %+v, %v", made, err)
	}
	made, err = read(map[string]string{"K09_ADDRESS": "https://k09", "REPORT_PEOPLE": "10"})
	if err != nil || made.Least != 10 {
		t.Errorf("own settings: %+v, %v", made, err)
	}
}

// A wrong setting ends the start: the unit does not choose another value by itself.
func TestWrongSettings(t *testing.T) {
	for _, wrong := range []map[string]string{
		{}, {"K09_ADDRESS": "k09"}, {"K09_ADDRESS": "https://k09", "REPORT_PEOPLE": "4"},
	} {
		if _, err := read(wrong); err == nil {
			t.Errorf("%v is accepted", wrong)
		}
	}
}
