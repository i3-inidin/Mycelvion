// How a consequence goes on after somebody was asked for it.

package incidents

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// Consequence returns the first consequence of the incident that a condition is true for.
func (i Incident) Consequence(condition func(Taken) bool) (Taken, bool) {
	index := slices.IndexFunc(i.Consequences, condition)
	if index < 0 {
		return Taken{}, false
	}
	return i.Consequences[index], true
}

// With returns the incident after one of its consequences has gone on, and what others hear of it. While
// an agent has to pass its tests again, its incident is revalidating.
func (i Incident) With(taken Taken, now time.Time) (Incident, []Change) {
	taken.Changed = wire.At(now)
	i.Consequences = slices.Clone(i.Consequences)
	for index, each := range i.Consequences {
		if each.ID == taken.ID {
			i.Consequences[index] = taken
		}
	}
	if i.State != Closed && taken.Consequence == rules.Revalidate {
		switch {
		case taken.State == Done:
			i.State = Revalidating
		case i.State == Revalidating:
			i.State = Acknowledged
			if i.Acknowledged.IsZero() {
				i.Acknowledged = wire.At(now)
			}
		}
	}
	return i, []Change{{What: HadConsequence, Taken: taken}}
}

// Revalidate returns the incident after a person has asked for the tests of its agent. It is false when
// the incident is closed, or when they were asked for before and that has not failed: K04 takes an incident
// once.
func (i Incident) Revalidate(now time.Time) (Incident, Change, bool) {
	before := i.has(func(each Taken) bool {
		return each.Consequence == rules.Revalidate && each.State != Failed
	})
	if before || i.State == Closed {
		return i, Change{}, false
	}
	made := Taken{
		ID: wire.NewID(), Consequence: rules.Revalidate, State: Requested, Scope: signals.Agent,
		Target: string(i.Agent), Created: wire.At(now),
	}
	i.Consequences = append(slices.Clone(i.Consequences), made)
	return i, Change{What: HadConsequence, Taken: made}, true
}
