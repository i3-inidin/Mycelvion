// Package config reads the settings that only this unit has.
package config

import (
	"errors"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy/holders"
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
)

const (
	day = 24 * time.Hour
	// threeYears is how long the evidence chain keeps the entries about requests at least. A year may be a
	// leap year.
	threeYears = 3*365 + 1
	// month is how long a holder may still repeat its confirmation.
	month = 30
	// lossesHandled is the setting with which an administrator says that losses are dealt with.
	lossesHandled = "LOSSES_HANDLED_UNTIL"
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
	// RulesAddress is where K03 has its catalogues, and ModelsAddress where K10 has its providers and models.
	RulesAddress  string
	ModelsAddress string
	// Keep is how long requests and legal holds stay after their end.
	Keep time.Duration
	// Handled is the time until which people have dealt with what the database lacks after a restore (K17 LLD 3.6);
	// zero if nobody has said so.
	Handled time.Time
	// Contact is whom people can ask about the platform, for the fact sheet; empty if nobody is named.
	Contact string
}

// Read reads the settings. The error is about the time of the losses; the frame of the unit reports the faults that the
// reader finds.
func Read(settings *config.Reader) (Config, error) {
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
	handled, err := handledUntil(settings.Optional(lossesHandled, ""))
	return Config{
		FactsAddress: settings.Address(facts), ObjectsAddress: settings.Address("K09_ADDRESS"),
		CheckpointsAddress: settings.Address("K13_CHECKPOINT_ADDRESS"), HolderAddresses: addresses,
		RulesAddress: settings.Address("K03_ADDRESS"), ModelsAddress: settings.Address("K10_ADDRESS"),
		Keep:    time.Duration(settings.Number("KEEP_DAYS", threeYears, month, 10*365+3)) * day,
		Contact: strings.TrimSpace(settings.Optional("CONTACT", "")), Handled: handled,
	}, err
}

// handledUntil reads the time until which losses are dealt with. Nobody can have dealt with one that is still to come.
func handledUntil(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	until, err := time.Parse(time.RFC3339Nano, text)
	if err != nil || time.Until(until) > 0 {
		return time.Time{}, errors.New("MYCELVION_K17_" + lossesHandled +
			" must be a time such as 2027-01-04T10:00:00.000Z that has passed")
	}
	return until, nil
}
