// Package api answers for k13.checkpoints.v1: which trees were signed, and whether signing goes on.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k13.checkpoints.v1.json
	checkpointsText []byte
	//go:embed generated/k13.errors.v1.json
	errorsText []byte
	//go:embed generated/k13.events.v1.json
	eventsText []byte

	// Checkpoints is the interface of the unit.
	Checkpoints = contract.MustLoad(checkpointsText)
	// Catalogue has the errors of K13.
	Catalogue = problem.MustLoad("k13", errorsText)
	// Events are the events of K13.
	Events = contract.MustLoad(eventsText)
)
