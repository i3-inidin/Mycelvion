// Package standin has what the tests need of other components besides their contracts.
package standin

import (
	_ "embed"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

//go:embed generated/k04.errors.v1.json
var registryErrors []byte

// RegistryErrors returns the errors of K04.
func RegistryErrors() *problem.Catalogue {
	return problem.MustLoad("k04", registryErrors)
}
