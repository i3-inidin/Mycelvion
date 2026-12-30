// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k17.privacy.v1.json
	privacyText []byte
	//go:embed generated/k17.events.v1.json
	eventsText []byte
	//go:embed generated/k17.errors.v1.json
	errorsText []byte
)

var (
	// Privacy is the contract k17.privacy.v1.
	Privacy = contract.MustLoad(privacyText)
	// Events is the contract k17.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k17", errorsText)
)
