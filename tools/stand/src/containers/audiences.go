// Which component gets tokens for which others in the stand.

package containers

import (
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

const (
	// Entrance is the component that people come in by.
	Entrance = "k01"
	// identityConfiguration is the contract of the document that tells K02 who gets tokens for whom.
	identityConfiguration = "k02.configuration.v1"
)

// audiences returns who gets tokens for whom. An installation lists only what its units call. The stand also plays
// components without a unit, or whose unit does not call yet what it may, so the contracts decide here. As K01 it
// stands for whoever has called a component with a token, and therefore K01 gets tokens for all.
func audiences(units *installation.Installation, callers []string) []installation.Audience {
	names := slices.Clone(callers)
	for _, unit := range units.Units {
		names = append(names, unit.Workload)
	}
	slices.Sort(names)
	entrance := installation.Audience{Name: Entrance}
	var listed []installation.Audience
	for _, name := range slices.Compact(names) {
		if !strings.Contains(name, "-") {
			entrance.For = append(entrance.For, name)
		}
		if reached := units.Reachable(name); name != Entrance && len(reached.For) > 0 {
			listed = append(listed, reached)
		}
	}
	return append(listed, entrance)
}

// listAudiences writes the list into the documents of K02.
func (s *Stand) listAudiences() error {
	for _, unit := range s.installation.Units {
		if unit.Configuration != identityConfiguration {
			continue
		}
		if err := s.Configure(unit.Workload, "audiences", s.audiences); err != nil {
			return err
		}
	}
	return nil
}

// GivesTokens reports whether K02 gives a workload tokens for a component.
func (s *Stand) GivesTokens(workload, component string) bool {
	return slices.ContainsFunc(s.audiences, func(each installation.Audience) bool {
		return each.Name == workload && slices.Contains(each.For, component)
	})
}
