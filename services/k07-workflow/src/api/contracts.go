// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k07.workflow.v1.json
	workflowText []byte
	//go:embed generated/k07.events.v1.json
	eventsText []byte
	//go:embed generated/k07.errors.v1.json
	errorsText []byte
)

var (
	// Workflow is the contract k07.workflow.v1.
	Workflow = contract.MustLoad(workflowText)
	// Events is the contract k07.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k07", errorsText)
)
