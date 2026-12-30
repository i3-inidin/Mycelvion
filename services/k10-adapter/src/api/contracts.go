// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k10.provider.v1.json
	providerText []byte
	//go:embed generated/k10.errors.v1.json
	errorsText []byte
)

var (
	// Provider is the contract k10.provider.v1.
	Provider = contract.MustLoad(providerText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k10", errorsText)
)
