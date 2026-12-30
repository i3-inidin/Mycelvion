// Package config reads the settings that only this unit has.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// FactsAddress is where K02 answers questions about people.
	FactsAddress string
	// RegistryAddress is where K04 says what is admitted.
	RegistryAddress string
}

// Read reads the settings. The frame of the unit reports what is wrong with them.
func Read(settings *config.Reader) Config {
	facts := "FACTS_ADDRESS"
	if settings.Optional(facts, "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		facts = "K02_ADDRESS"
	}
	return Config{FactsAddress: settings.Address(facts), RegistryAddress: settings.Address("K04_ADDRESS")}
}
