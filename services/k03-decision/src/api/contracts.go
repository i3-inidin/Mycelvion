// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k03.decision.v1.json
	decisionText []byte
	//go:embed generated/k03.events.v1.json
	eventsText []byte
	//go:embed generated/k03.errors.v1.json
	errorsText []byte
)

var (
	// Decision is the contract k03.decision.v1.
	Decision = contract.MustLoad(decisionText)
	// Events is the contract k03.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k03", errorsText)
)
