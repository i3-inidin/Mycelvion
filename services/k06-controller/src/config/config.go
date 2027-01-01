// Package config reads the settings that only this unit has.
package config

import (
	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// cent is the hundredth part of a euro in the unit of session.Cost.
const cent = 10_000

// Tests reads the limits of the tests of agents. The frame of the unit reports the faults that the reader
// finds.
func Tests(settings *config.Reader) cases.Limits {
	return cases.Limits{
		AtOnce:    settings.Number("TESTS_AT_ONCE", 4, 1, 100),
		Sandboxes: settings.Number("SANDBOXES", 20, 1, 10_000),
		Cost:      session.Cost(settings.Number("TEST_COST_CENTS", 100, 1, 100_000) * cent),
	}
}
