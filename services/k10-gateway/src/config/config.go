// Package config reads the settings of the gateway from the environment.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// Config are the settings besides those of every unit, of the trust kernel, of the database and of the
// event transport.
type Config struct {
	// FactsAddress is where K02 answers for its directory, RegistryAddress where K04 is.
	FactsAddress, RegistryAddress string
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	read := Config{RegistryAddress: settings.Address("K04_ADDRESS")}
	if settings.Optional("FACTS_ADDRESS", "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		read.FactsAddress = settings.Address("K02_ADDRESS")
	} else {
		read.FactsAddress = settings.Address("FACTS_ADDRESS")
	}
	return read
}
