// Package api has the contracts of the unit. It provides no operations; it only publishes events.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k15.events.v1.json
	eventsText []byte
	//go:embed generated/k15.errors.v1.json
	errorsText []byte
)

var (
	// Events is the contract k15.events.v1, whose event k15.anomaly the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error of the component.
	Catalogue = problem.MustLoad("k15", errorsText)
)
