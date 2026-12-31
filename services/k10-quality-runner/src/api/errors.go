// Package api has the errors of K10. The unit provides no contract: it calls the gateway, and nobody
// calls it.
package api

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

//go:embed generated/k10.errors.v1.json
var errorsText []byte

// Catalogue has every error the component can return.
var Catalogue = problem.MustLoad("k10", errorsText)
