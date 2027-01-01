// Which component gets tokens for which others in the stand.

package containers

import (
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

const (
	// Entrance is the unit of K01 that the stand plays: people sign in over it, and it gets tokens for every component.
	// So the real K01 gets no more than in an installation.
	Entrance = "k01-stand"
	// identityConfiguration is the contract of the document that tells K02 who gets tokens for whom.
	identityConfiguration = "k02.configuration.v1"
)

// audiences returns who gets tokens for whom. The units get the list of a real installation, so a call that a
// description lacks fails here as well. Only workloads that the stand alone plays get what the contracts allow them,
// and the entrance gets everything.
func audiences(units *installation.Installation, callers []string) []installation.Audience {
	names, known := slices.Clone(callers), map[string]bool{Entrance: true}
	for _, unit := range units.Units {
		names, known[unit.Workload] = append(names, unit.Workload), true
	}
	slices.Sort(names)
	listed, entrance := units.Audiences(), installation.Audience{Name: Entrance}
	for _, name := range slices.Compact(names) {
		if !strings.Contains(name, "-") {
			entrance.For = append(entrance.For, name)
		}
		if reached := units.Reachable(name); !known[name] && len(reached.For) > 0 {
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
