// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k11.tool.v1.json
	toolText []byte
	//go:embed generated/k11.errors.v1.json
	errorsText []byte
)

var (
	// Tool is the contract k11.tool.v1.
	Tool = contract.MustLoad(toolText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k11", errorsText)
)
