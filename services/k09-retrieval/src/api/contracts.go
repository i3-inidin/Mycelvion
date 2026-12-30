// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k09.retrieval.v1.json
	retrievalText []byte
	//go:embed generated/k09.availability.v1.json
	availabilityText []byte
	//go:embed generated/k09.events.v1.json
	eventsText []byte
	//go:embed generated/k09.errors.v1.json
	errorsText []byte
)

var (
	// Retrieval is the contract k09.retrieval.v1.
	Retrieval = contract.MustLoad(retrievalText)
	// Availability is the contract k09.availability.v1.
	Availability = contract.MustLoad(availabilityText)
	// Events is the contract k09.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k09", errorsText)
)
