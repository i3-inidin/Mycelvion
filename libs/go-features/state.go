// What is on at one moment.

package features

import (
	"maps"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// place is a feature in an area.
type place struct {
	feature string
	area    wire.Area
}

// State says which features are on in which areas. It never changes. In the zero State all are off.
type State struct {
	on map[place]bool
}

// On reports whether a feature is on in an area.
func (s State) On(feature string, area wire.Area) bool {
	return s.on[place{feature, area}]
}

// without returns the state with a feature off in some areas.
func (s State) without(feature string, areas []wire.Area) State {
	left := maps.Clone(s.on)
	for _, area := range areas {
		delete(left, place{feature, area})
	}
	return State{on: left}
}
