// Package config reads the settings that only this unit has.
package config

import "github.com/i3-inidin/Mycelvion/libs/go-service/config"

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// FactsAddress is where K02 answers questions about people.
	FactsAddress string
	// ObjectsAddress is where K09 erases objects that the controller has chosen.
	ObjectsAddress string
	// CheckpointsAddress is where K13 gives its signed checkpoints.
	CheckpointsAddress string
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	facts := "FACTS_ADDRESS"
	if settings.Optional(facts, "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		facts = "K02_ADDRESS"
	}
	return Config{
		FactsAddress: settings.Address(facts), ObjectsAddress: settings.Address("K09_ADDRESS"),
		CheckpointsAddress: settings.Address("K13_CHECKPOINT_ADDRESS"),
	}
}
