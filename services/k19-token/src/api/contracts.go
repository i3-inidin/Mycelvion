// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k19.action-token.v1.json
	actionTokenText []byte
	//go:embed generated/k19.events.v1.json
	eventsText []byte
	//go:embed generated/k19.errors.v1.json
	errorsText []byte
)

var (
	// ActionToken is the contract k19.action-token.v1.
	ActionToken = contract.MustLoad(actionTokenText)
	// Events is the contract k19.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k19", errorsText)
)
