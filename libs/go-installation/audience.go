// Who needs tokens for whom.

package installation

import (
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

// Audience names a workload and the components that it gets access tokens for, as K02 reads it from its
// configuration (k02.configuration.v1, audiences).
type Audience struct {
	Name string   `json:"name"`
	For  []string `json:"for"`
}

// Audiences returns for every unit the components that it calls with a token. A unit without such calls is not among
// them, and K02 gives it none.
func (i *Installation) Audiences() []Audience {
	var listed []Audience
	for _, unit := range i.Units {
		if needed := i.audience(unit.Workload, unit.Calls); len(needed.For) > 0 {
			listed = append(listed, needed)
		}
	}
	return listed
}

// Reachable returns the components that the contracts let a workload call with a token, whether or not a unit does.
// Only a test installation, which also plays components, needs so much.
func (i *Installation) Reachable(workload string) Audience {
	return i.audience(workload, slices.Collect(maps.Keys(i.contracts)))
}

// audience returns the components for which a workload needs tokens when it calls some contracts.
func (i *Installation) audience(workload string, contracts []string) Audience {
	needed := Audience{Name: workload}
	for _, name := range contracts {
		if slices.ContainsFunc(i.contracts[name].Operations(), func(operation *contract.Operation) bool {
			return takesToken(operation) && operation.AllowsCaller(workload)
		}) {
			needed.For = append(needed.For, componentOf(name))
		}
	}
	slices.Sort(needed.For)
	needed.For = slices.Compact(needed.For)
	return needed
}

// takesToken reports whether somebody can be behind a call of an operation.
func takesToken(operation *contract.Operation) bool {
	callers := operation.Callers()
	return callers == contract.PersonOrAgent || callers == contract.ComponentOrPerson
}
