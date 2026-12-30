// Package api has the contracts of the unit and answers for them.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

var (
	//go:embed generated/k21.incidents.v1.json
	incidentsText []byte
	//go:embed generated/k21.report.v1.json
	reportText []byte
	//go:embed generated/k21.errors.v1.json
	errorsText []byte
)

var (
	// Incidents is the contract k21.incidents.v1.
	Incidents = contract.MustLoad(incidentsText)
	// Report is the contract k21.report.v1, whose events the unit publishes.
	Report = contract.MustLoad(reportText)
	// Catalogue has every error the component can return.
	Catalogue = problem.MustLoad("k21", errorsText)
)
