// How a consequence goes on after somebody was asked for it.

package incidents

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Consequence returns the first consequence of the incident that a condition is true for.
func (i Incident) Consequence(condition func(Taken) bool) (Taken, bool) {
	index := slices.IndexFunc(i.Consequences, condition)
	if index < 0 {
		return Taken{}, false
	}
	return i.Consequences[index], true
}

// With returns the incident after one of its consequences has gone on, and what others hear of it.
func (i Incident) With(taken Taken, now time.Time) (Incident, []Change) {
	taken.Changed = wire.At(now)
	i.Consequences = slices.Clone(i.Consequences)
	for index, each := range i.Consequences {
		if each.ID == taken.ID {
			i.Consequences[index] = taken
		}
	}
	return i, []Change{{What: HadConsequence, Taken: taken}}
}
