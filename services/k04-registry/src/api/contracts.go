// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k04.registry.v1.json
	registryText []byte
	//go:embed generated/k04.events.v1.json
	eventsText []byte
	//go:embed generated/k04.errors.v1.json
	errorsText []byte
)

var (
	// Registry is the contract k04.registry.v1.
	Registry = contract.MustLoad(registryText)
	// Events is the contract k04.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k04", errorsText)
)
