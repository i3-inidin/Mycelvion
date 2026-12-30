// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k15.quality.v1.json
	qualityText []byte
	//go:embed generated/k15.events.v1.json
	eventsText []byte
	//go:embed generated/k15.errors.v1.json
	errorsText []byte
)

var (
	// Quality is the contract k15.quality.v1.
	Quality = contract.MustLoad(qualityText)
	// Events is the contract k15.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k15", errorsText)
)
