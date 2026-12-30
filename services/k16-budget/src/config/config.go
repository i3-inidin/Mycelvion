// Package config reads the settings that only this unit has.
package config

import (
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/people"
	"github.com/i3-inidin/Mycelvion/services/k16-budget/src/domain/periods"
)

// How many people have to be behind a figure (K16 LLD 4). With fewer than three, one of them could
// work out what the other used.
const standardPeople, leastPeople, mostPeople = 5, 3, 1000

// The connections to the database, as go-store reads them. K16 needs at least two: one for what waits
// for K13 and one for what does not.
const standardConnections, leastConnections, mostConnections = 10, 2, 200

// Config has the settings of the unit besides those of the libraries.
type Config struct {
	// FactsAddress is where K02 answers questions about people.
	FactsAddress string
	// PrivacyAddress is where K17 takes confirmations and knows the legal holds.
	PrivacyAddress string
	// Calendar says when periods begin in the time zone of the installation.
	Calendar periods.Calendar
	// Least is how many people have to be behind a figure that others see.
	Least people.Least
	// Proving is how many transactions may wait for K13 at a time: half of the connections. The others
	// stay free for the reservations of calls, which do not need K13.
	Proving int
}

// Read reads the settings. The frame of the unit reports the faults that the reader finds.
func Read(settings *config.Reader) (Config, error) {
	connections := settings.Number("DATABASE_CONNECTIONS", standardConnections, leastConnections, mostConnections)
	read := Config{
		Least:   people.Least(settings.Number("REPORT_PEOPLE", standardPeople, leastPeople, mostPeople)),
		Proving: connections / 2, PrivacyAddress: settings.Address("K17_ADDRESS"),
	}
	if settings.Optional("FACTS_ADDRESS", "") == "" {
		// One unit of K02 answers everything unless the installation runs its directory apart.
		read.FactsAddress = settings.Address("K02_ADDRESS")
	} else {
		read.FactsAddress = settings.Address("FACTS_ADDRESS")
	}
	calendar, err := periods.In(settings.Optional("TIME_ZONE", "UTC"))
	if err != nil {
		return Config{}, fmt.Errorf("MYCELVION_K16_TIME_ZONE: %w", err)
	}
	read.Calendar = calendar
	return read, nil
}
