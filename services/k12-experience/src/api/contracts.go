// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k12.experience.v1.json
	experienceText []byte
	//go:embed generated/k12.events.v1.json
	eventsText []byte
	//go:embed generated/k12.errors.v1.json
	errorsText []byte
)

var (
	// Experience is the contract k12.experience.v1.
	Experience = contract.MustLoad(experienceText)
	// Events is the contract k12.events.v1, whose events the unit publishes.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k12", errorsText)
)
