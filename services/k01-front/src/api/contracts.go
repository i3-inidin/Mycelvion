// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k01.external.v1.json
	externalText []byte
	//go:embed generated/k01.verification.v1.json
	verificationText []byte
	//go:embed generated/k01.errors.v1.json
	errorsText []byte
)

var (
	// External is the contract k01.external.v1.
	External = contract.MustLoad(externalText)
	// Verification is the contract k01.verification.v1.
	Verification = contract.MustLoad(verificationText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k01", errorsText)
)
