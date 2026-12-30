package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/contracttest"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// The unit keeps its contracts, whether an operation is built or not.
func TestContracts(t *testing.T) {
	contracttest.Check(t, contracttest.Unit{
		Component: component(switches.Shipped), Settings: settingsOf(t, servicetest.New(t)),
		DuringHalt: []string{"getFeatureState"},
	})
}
