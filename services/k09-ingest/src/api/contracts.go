// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k09.ingest.v1.json
	ingestText []byte
	//go:embed generated/k09.events.v1.json
	eventsText []byte
	//go:embed generated/k09.errors.v1.json
	errorsText []byte
)

var (
	// Ingest is the contract k09.ingest.v1.
	Ingest = contract.MustLoad(ingestText)
	// Events is the contract k09.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k09", errorsText)
)
