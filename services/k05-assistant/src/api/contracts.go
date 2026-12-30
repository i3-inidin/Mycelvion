// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k05.assistant.v1.json
	assistantText []byte
	//go:embed generated/k05.events.v1.json
	eventsText []byte
	//go:embed generated/k05.errors.v1.json
	errorsText []byte
)

var (
	// Assistant is the contract k05.assistant.v1.
	Assistant = contract.MustLoad(assistantText)
	// Events is the contract k05.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k05", errorsText)
)
