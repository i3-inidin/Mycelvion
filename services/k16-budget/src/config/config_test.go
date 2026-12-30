package config_test

import (
	"testing"
	"time"

	settings "github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/config"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// read reads the given settings, by their names without the prefix.
func read(values map[string]string) (config.Config, error) {
	reader := settings.New("k16", func(name string) (string, bool) {
		value, found := values[name[len("MYCELVION_K16_"):]]
		return value, found
	})
	made, err := config.Read(reader)
	if err == nil {
		err = reader.Err()
	}
	return made, err
}

func TestSettings(t *testing.T) {
	moment := time.Date(2026, 7, 1, 21, 30, 0, 0, time.UTC)
	made, err := read(map[string]string{"K02_ADDRESS": "https://k02"})
	if err != nil || made.FactsAddress != "https://k02" || made.Least != 5 || made.Proving != 5 {
		t.Errorf("standard settings: %+v, %v", made, err)
	}
	if start := made.Calendar.At(periods.Day, moment).Start; start.Day() != 1 {
		t.Errorf("a day begins at %s", start)
	}
	made, err = read(map[string]string{
		"FACTS_ADDRESS": "https://directory", "TIME_ZONE": "Europe/Tallinn", "REPORT_PEOPLE": "7",
		"DATABASE_CONNECTIONS": "2",
	})
	if err != nil || made.FactsAddress != "https://directory" || made.Least != 7 || made.Proving != 1 {
		t.Errorf("own settings: %+v, %v", made, err)
	}
	if start := made.Calendar.At(periods.Day, moment).Start; !start.Equal(moment.Add(-30 * time.Minute)) {
		t.Errorf("a day in Tallinn begins at %s", start)
	}
}

// A wrong setting ends the start: the unit does not choose another value by itself.
func TestWrongSettings(t *testing.T) {
	for name, value := range map[string]string{
		"TIME_ZONE": "Tallinn", "REPORT_PEOPLE": "2", "FACTS_ADDRESS": "k02", "DATABASE_CONNECTIONS": "1",
	} {
		if _, err := read(map[string]string{"K02_ADDRESS": "https://k02", name: value}); err == nil {
			t.Errorf("%s=%s is accepted", name, value)
		}
	}
}
