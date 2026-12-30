// Packages of action types that an installation adds to those of the product (K11 LLD 2.3, ADR-0023).

package manifest

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

// productPrefixes begin the action types that the product ships; no package has them (contract
// k11.action-package.v1).
var productPrefixes = []string{"mail", "file", "calendar", "ticket", "workflow", "payment", "skill"}

// actionTypeGroup is a package (contract k11.action-package.v1).
type actionTypeGroup struct {
	Namespace   string                    `json:"namespace"`
	Types       map[string]jsontext.Value `json:"types"`
	TargetKinds []struct {
		Kind      string `json:"kind"`
		DataClass string `json:"data_class"`
	} `json:"target_kinds"`
	ScopePatterns []string `json:"scope_patterns"`
}

// app returns what a standard application declares. The types of its package are admitted with it.
func (c content) app() (Manifest, error) {
	types := orNone(c.ActionTypes)
	if c.Package == nil {
		return Manifest{Limits: limits.Limits{ActionTypes: types}}, nil
	}
	var classes []string
	for _, target := range c.Package.TargetKinds {
		classes = append(classes, target.DataClass)
	}
	for name := range c.Package.Types {
		if !slices.Contains(types, name) {
			types = append(types, name)
		}
	}
	slices.Sort(types)
	return Manifest{
		Namespace: c.Package.Namespace, DataClasses: classes, Limits: limits.Limits{ActionTypes: types},
	}, c.Package.check()
}

// check refuses a package that reaches into the names of others.
func (g *actionTypeGroup) check() error {
	if slices.Contains(productPrefixes, g.Namespace) {
		return &Fault{Detail: "package: the namespace " + g.Namespace + " belongs to the product"}
	}
	names := slices.Clone(g.ScopePatterns)
	for name := range g.Types {
		names = append(names, name)
	}
	for _, target := range g.TargetKinds {
		names = append(names, target.Kind)
	}
	for _, name := range names {
		if !strings.HasPrefix(name, g.Namespace+".") {
			return &Fault{Detail: "package: " + name + " is outside of the namespace " + g.Namespace}
		}
	}
	return nil
}
