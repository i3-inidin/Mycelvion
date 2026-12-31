// Package config reads the settings that only this unit has.
package config

import (
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// FactsAddress is where K02 answers questions about people.
	FactsAddress string
	// ObjectsAddress is where K09 erases objects that the controller has chosen.
	ObjectsAddress string
	// CheckpointsAddress is where K13 gives its signed checkpoints.
	CheckpointsAddress string
	// HolderAddresses is where the holders with an export hand over what they have about a person, by
	// their component (contract k17.holders.v1).
	HolderAddresses map[string]string
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	facts := "FACTS_ADDRESS"
	if settings.Optional(facts, "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		facts = "K02_ADDRESS"
	}
	addresses := map[string]string{}
	for _, each := range holders.All() {
		if each.Export != nil {
			addresses[each.Component] = settings.Address(strings.ToUpper(each.Component) + "_ADDRESS")
		}
	}
	return Config{
		FactsAddress: settings.Address(facts), ObjectsAddress: settings.Address("K09_ADDRESS"),
		CheckpointsAddress: settings.Address("K13_CHECKPOINT_ADDRESS"), HolderAddresses: addresses,
	}
}
