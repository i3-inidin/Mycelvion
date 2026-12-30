// Package config reads the settings that only this unit has.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// FactsAddress is where K02 answers questions about people.
	FactsAddress string
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	if settings.Optional("FACTS_ADDRESS", "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		return Config{FactsAddress: settings.Address("K02_ADDRESS")}
	}
	return Config{FactsAddress: settings.Address("FACTS_ADDRESS")}
}
