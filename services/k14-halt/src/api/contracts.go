// Package api answers for the contracts of the kill switch.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k14.halt.v1.json
	haltText []byte
	//go:embed generated/k14.errors.v1.json
	errorsText []byte
)

var (
	// Halt is the contract k14.halt.v1.
	Halt = contract.MustLoad(haltText)
	// Catalogue has every error the kill switch can return.
	Catalogue = problem.MustLoad("k14", errorsText)
)
