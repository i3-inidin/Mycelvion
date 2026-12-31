// Package api has the contracts of K02 and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k02.identity.v1.json
	identityText []byte
	//go:embed generated/k02.events.v1.json
	eventsText []byte
	//go:embed generated/k02.errors.v1.json
	errorsText []byte
)

var (
	// Identity is the contract k02.identity.v1.
	Identity = contract.MustLoad(identityText)
	// Events is the contract k02.events.v1, whose events the units of K02 publish.
	Events = contract.MustLoad(eventsText)
	// Catalogue has every error K02 can return.
	Catalogue = problem.MustLoad("k02", errorsText)
)
