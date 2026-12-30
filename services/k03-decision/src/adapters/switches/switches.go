// Package switches tells the rules which operator features are on (ADR-0028). K18 has their state, and
// libs/go-features follows it.
package switches

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-features"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// component is the name of K03 in the feature catalogue.
const component = "k03"

// Switches implements policy.Switches.
type Switches struct {
	// Enforced are the features that rules can belong to.
	Enforced []string

	follower *features.Follower
}

// Connect follows the state of the features as long as the unit runs.
func Connect(base *unit.Base, bus *events.Bus) (*Switches, error) {
	enforced, err := Enforced()
	if err != nil {
		return nil, err
	}
	follower, err := features.Connect(base, bus)
	if err != nil {
		return nil, err
	}
	return &Switches{Enforced: enforced, follower: follower}, nil
}

// Enforced returns the features that the catalogue lets K03 enforce, in alphabetical order. K18 tells K03
// about no others.
func Enforced() ([]string, error) {
	shipped, err := features.Shipped()
	if err != nil {
		return nil, err
	}
	var found []string
	for feature, components := range shipped {
		if slices.Contains(components, component) {
			found = append(found, feature)
		}
	}
	slices.Sort(found)
	return found, nil
}

// On implements policy.Switches.
func (s *Switches) On(area wire.Area) []string {
	state, _ := s.follower.State()
	return slices.DeleteFunc(slices.Clone(s.Enforced), func(feature string) bool { return !state.On(feature, area) })
}
