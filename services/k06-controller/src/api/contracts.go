// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k06.runtime.v1.json
	runtimeText []byte
	//go:embed generated/k06.events.v1.json
	eventsText []byte
	//go:embed generated/k06.errors.v1.json
	errorsText []byte
)

var (
	// Runtime is the contract k06.runtime.v1.
	Runtime = contract.MustLoad(runtimeText)
	// Events is the contract k06.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k06", errorsText)
)
