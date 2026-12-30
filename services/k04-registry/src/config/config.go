// Package config reads what the operator decides for K04.
package config

import (
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-service/config"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// firstKinds are the kinds of stage 1 (K04 HLD, stages).
const firstKinds = "agent,model"

// Kinds returns the kinds that the installation registers: those of the setting KINDS, separated by
// commas, or agents and models.
func Kinds(settings *config.Reader) ([]registry.Kind, error) {
	var kinds []registry.Kind
	for name := range strings.SplitSeq(settings.Optional("KINDS", firstKinds), ",") {
		kind := registry.Kind(strings.TrimSpace(name))
		if !slices.Contains(registry.Kinds(), kind) {
			return nil, fmt.Errorf("the setting KINDS must be a list of %v, separated by commas", registry.Kinds())
		}
		kinds = append(kinds, kind)
	}
	return kinds, nil
}
