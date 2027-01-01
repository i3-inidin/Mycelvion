// What a person learns about the halts that keep them from working (K01 LLD part 4, 3.3).

package api

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// unknown is the scope when nobody can say what is halted.
const unknown = "unknown"

// Halts knows what is halted.
type Halts interface {
	// InForce returns the halts in force, or an error when nobody can say which there are.
	InForce() ([]halt.Halt, error)
}

// standstill is a halt of the installation or of an area as everybody in it may know it: without who has ordered
// it and why.
type standstill struct {
	Scope  string    `json:"scope"`
	Area   wire.Area `json:"area,omitzero"`
	Effect string    `json:"effect"`
	// Since is when it was ordered, or zero when nobody can say what is halted.
	Since wire.Timestamp `json:"since,omitzero"`
}

// standingStill returns what is halted for somebody with some areas. Halts of agents, tools and other parts are
// for those who may order or release them. Without a current state everything counts as halted.
func standingStill(halts Halts, areas []wire.Area) []standstill {
	inForce, err := halts.InForce()
	if err != nil {
		return []standstill{{Scope: unknown, Effect: halt.Stop}}
	}
	all := []standstill{}
	for _, each := range inForce {
		found := standstill{Scope: string(halt.Installation), Effect: each.Effect}
		switch {
		case each.Scope == halt.Area && slices.Contains(areas, wire.Area(each.Target)):
			found.Scope, found.Area = string(halt.Area), wire.Area(each.Target)
		case each.Scope != halt.Installation && each.Scope != halt.System:
			continue
		}
		// Two halts that stop the same are one for the person, since the first of them.
		same := slices.IndexFunc(all, func(other standstill) bool {
			return other.Scope == found.Scope && other.Area == found.Area && other.Effect == found.Effect
		})
		found.Since = each.Created
		switch {
		case same < 0:
			all = append(all, found)
		case found.Since.Before(all[same].Since.Time):
			all[same].Since = found.Since
		}
	}
	return all
}
