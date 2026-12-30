// Package config reads the settings that only this unit has.
package config

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// longestComparison is the time after which a change whose confirmation got lost takes effect at the
// latest (K18 LLD part 2, 4.5).
const longestComparison = time.Minute

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// Comparison is the time between two comparisons with the evidence chain.
	Comparison time.Duration
	// SecondPerson says that two people have to confirm every activation.
	SecondPerson bool
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	return Config{
		Comparison:   settings.Duration("COMPARISON_INTERVAL", longestComparison, time.Second, longestComparison),
		SecondPerson: settings.Number("ACTIVATION_PEOPLE", 1, 1, 2) == 2,
	}
}
