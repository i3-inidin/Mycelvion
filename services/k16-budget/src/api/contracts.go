// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k16.budget.v1.json
	budgetText []byte
	//go:embed generated/k16.events.v1.json
	eventsText []byte
	//go:embed generated/k16.errors.v1.json
	errorsText []byte
)

var (
	// Budget is the contract k16.budget.v1.
	Budget = contract.MustLoad(budgetText)
	// Events is the contract k16.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k16", errorsText)
)
