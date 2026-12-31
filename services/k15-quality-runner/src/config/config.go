// Package config reads what the operator has decided for the quality of the answers (K15 LLD 4.1 and 4.2;
// contract k15.configuration.v1).
package config

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// nightly is the time at which the runs of the night begin if the operator says nothing.
const nightly = "01:00"

//go:embed generated/k15.configuration.v1.json
var configurationText []byte

// form is the contract of the configuration.
var form = contract.MustLoad(configurationText)

// Configuration is what counts in this installation.
type Configuration struct {
	// Nightly is the time of the day in UTC at which all test sets run.
	Nightly time.Duration
	// Launched is the first day of regular use; the zero time when there is none yet.
	Launched time.Time
	Sets     []testsets.Set
}

// Read returns the configuration from the file that the settings name.
func Read(settings *config.Reader) (Configuration, error) {
	text := settings.File("CONFIGURATION_FILE")
	if err := settings.Err(); err != nil {
		return Configuration{}, err
	}
	read, err := Parse(text)
	if err != nil {
		return Configuration{}, fmt.Errorf("configuration: %w", err)
	}
	return read, nil
}

// Parse reads the configuration of an installation. What it leaves out has the value of the product.
func Parse(text []byte) (Configuration, error) {
	if err := form.CheckDocument(text); err != nil {
		return Configuration{}, err
	}
	said := struct {
		Nightly  string         `json:"nightly"`
		Launched string         `json:"launched"`
		TestSets []testsets.Set `json:"test_sets"`
	}{Nightly: nightly}
	if err := json.Unmarshal(text, &said); err != nil {
		return Configuration{}, fmt.Errorf("read document: %w", err)
	}
	made := Configuration{Sets: said.TestSets}
	clock, err := time.Parse("15:04", said.Nightly)
	if err != nil {
		return Configuration{}, fmt.Errorf("nightly: %w", err)
	}
	made.Nightly = time.Duration(clock.Hour())*time.Hour + time.Duration(clock.Minute())*time.Minute
	if said.Launched != "" {
		if made.Launched, err = time.Parse(time.DateOnly, said.Launched); err != nil {
			return Configuration{}, fmt.Errorf("launched: %w", err)
		}
	}
	return made, testsets.Check(made.Sets)
}
