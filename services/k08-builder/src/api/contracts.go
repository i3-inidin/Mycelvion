// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k08.builder.v1.json
	builderText []byte
	//go:embed generated/k08.events.v1.json
	eventsText []byte
	//go:embed generated/k08.errors.v1.json
	errorsText []byte
)

var (
	// Builder is the contract k08.builder.v1.
	Builder = contract.MustLoad(builderText)
	// Events is the contract k08.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k08", errorsText)
)
