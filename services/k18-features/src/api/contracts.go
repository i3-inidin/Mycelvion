// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k18.features.v1.json
	featuresText []byte
	//go:embed generated/k18.events.v1.json
	eventsText []byte
	//go:embed generated/k18.errors.v1.json
	errorsText []byte
)

var (
	// Features is the contract k18.features.v1.
	Features = contract.MustLoad(featuresText)
	// Events is the contract k18.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k18", errorsText)
)
