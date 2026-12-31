// Data classes of the steps (K07 LLD 8.1).

package definition

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// CheckClasses checks the data class that the author has declared for each step. ranks has every class of the
// installation with its rank, and allowed those that the purpose of the definition has.
func (d *Definition) CheckClasses(ranks map[string]int, allowed []string) Problems {
	var found Problems
	fits := func(place, class string) {
		if _, known := ranks[class]; !known {
			found.add(place, "the installation has no data class "+class)
		} else if !slices.Contains(allowed, class) {
			found.add(place, "the purpose "+d.Purpose+" does not allow "+class)
		}
	}
	for _, step := range d.Steps {
		if record := step.MemberTask.RecordTo; record != nil {
			fits(step.place+"/member_task/record_to/data_class", record.DataClass)
		}
		if step.Kind != AgentStep && step.Kind != ActionStep {
			continue
		}
		fits(step.place+"/data_class", step.DataClass)
		for _, source := range step.reads() {
			from, isStep := d.Step(source.Name)
			if isStep && from.Kind == AgentStep && isAbove(ranks, from.DataClass, step.DataClass) {
				found.add(step.place+"/data_class", "is below that of "+from.ID+", whose output the step reads")
			}
		}
	}
	return found
}

// reads returns what the expression of an agent or an action reads.
func (s *Step) reads() []expressions.Source {
	if s.Kind == AgentStep {
		return s.Input.Sources()
	}
	return s.Params.Sources()
}

// isAbove reports whether one class needs more protection than another. Nobody knows that of a class that the
// installation does not have, which is a problem of its own.
func isAbove(ranks map[string]int, class, other string) bool {
	rank, known := ranks[class]
	limit, otherKnown := ranks[other]
	return known && otherKnown && rank > limit
}
