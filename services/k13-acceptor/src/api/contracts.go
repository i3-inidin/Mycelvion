// Package api answers for k13.evidence.v1 (K13 LLD 1.1): it takes entries from the components, returns
// the places the chain gives them, and shows entries and proofs to those who may see them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k13.evidence.v1.json
	evidenceText []byte
	//go:embed generated/k13.event-types.v1.json
	typesText []byte
	//go:embed generated/k13.event-types.released.v1.json
	releasedText []byte
	//go:embed generated/k13.errors.v1.json
	errorsText []byte
	//go:embed generated/k13.events.v1.json
	eventsText []byte

	// Evidence is the interface of K13.
	Evidence = contract.MustLoad(evidenceText)
	// Types are the types of entries with their writers and fields.
	Types = contract.MustLoad(typesText)
	// Released are the versions of types that only earlier releases wrote.
	Released = contract.MustLoad(releasedText)
	// Catalogue has the errors of K13.
	Catalogue = problem.MustLoad("k13", errorsText)
	// Events are the events of K13.
	Events = contract.MustLoad(eventsText)
)
