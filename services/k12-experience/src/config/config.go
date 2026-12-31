// Package config reads the settings that only this unit has.
package config

import (
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k12-experience/src/domain/reports"
)

// How many people have to be behind a figure in a report (K12 LLD 4.1). An installation can ask for
// more, never for fewer.
const leastPeople, mostPeople = 5, 1000

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// Knowledge is the address of K09, whose deletion log the unit reads.
	Knowledge string
	// Privacy is the address of K17, which sends the requests of people and knows the legal holds.
	Privacy string
	// Facts is where K02 says how it stands with people.
	Facts string
	// Least is how many people have to be behind a figure that others see.
	Least reports.Least
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) Config {
	facts := "FACTS_ADDRESS"
	if settings.Optional(facts, "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		facts = "K02_ADDRESS"
	}
	return Config{
		Knowledge: settings.Address("K09_ADDRESS"),
		Privacy:   settings.Address("K17_ADDRESS"),
		Facts:     settings.Address(facts),
		Least:     reports.Least(settings.Number("REPORT_PEOPLE", leastPeople, leastPeople, mostPeople)),
	}
}
