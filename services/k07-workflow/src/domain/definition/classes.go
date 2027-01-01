// Data classes of the steps, and of what they read (K07 LLD 8.1).

package definition

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/expressions"
)

// Classes are the data classes of an installation, as a definition has to do with them.
type Classes struct {
	// Ranks has every class with its rank. A higher one needs more protection.
	Ranks map[string]int
	// Allowed are those that the purpose of the definition has.
	Allowed []string
	// Unlabelled is the class of content without a label. What people write has it when the definition names none.
	Unlabelled string
}

// CheckClasses checks the data class of the inputs, the forms and the steps. No agent and no action may read
// what has a higher class than the step itself, so the class of a step is never too low.
func (d *Definition) CheckClasses(installed Classes) Problems {
	check := &classCheck{Classes: installed, definition: d}
	if len(d.Inputs) > 0 || d.Trigger != nil {
		check.fits("/inputs_data_class", d.InputsClass)
	}
	for _, name := range names(d.Forms) {
		check.fits("/forms/"+name+"/data_class", d.Forms[name].DataClass)
	}
	for _, step := range d.Steps {
		check.step(step)
	}
	return check.found
}

// classCheck collects what is wrong with the classes of a definition.
type classCheck struct {
	Classes

	definition *Definition
	found      Problems
}

// fits checks a class that the definition names. An empty one is that of content without a label.
func (c *classCheck) fits(place, class string) {
	from := ""
	if class == "" {
		class, from = c.Unlabelled, ", that of content without a label, and the definition names none"
	}
	if _, known := c.Ranks[class]; !known {
		c.found.add(place, "the installation has no data class "+class+from)
	} else if !slices.Contains(c.Allowed, class) {
		c.found.add(place, "the purpose "+c.definition.Purpose+" does not allow "+class+from)
	}
}

// step checks the class of a step that has one.
func (c *classCheck) step(step *Step) {
	if record := step.MemberTask.RecordTo; record != nil {
		place := step.place + "/member_task/record_to/data_class"
		c.fits(place, record.DataClass)
		if form := step.MemberTask.Form.Name(); form != "" && c.isAbove(c.ofForm(form), record.DataClass) {
			c.found.add(place, "is below that of the form "+form+", which it records")
		}
	}
	if step.Kind != AgentStep && step.Kind != ActionStep {
		return
	}
	c.fits(step.place+"/data_class", step.DataClass)
	for _, source := range step.reads() {
		if c.isAbove(c.ofSource(source.Name), step.DataClass) {
			c.found.add(step.place+"/data_class", "is below that of "+source.Name+", which the step reads")
		}
	}
}

// ofSource returns the class of the inputs or of what a step leaves behind. The outcome of a task without a
// form is only a word of the definition and has none.
func (c *classCheck) ofSource(name string) string {
	if name == expressions.Inputs {
		return c.orUnlabelled(c.definition.InputsClass)
	}
	step, there := c.definition.Step(name)
	if !there {
		return ""
	}
	if form := step.Form.Name(); form != "" {
		return c.ofForm(form)
	}
	return step.DataClass
}

// ofForm returns the class of what people fill in.
func (c *classCheck) ofForm(name string) string {
	return c.orUnlabelled(c.definition.Forms[name].DataClass)
}

func (c *classCheck) orUnlabelled(class string) string {
	if class == "" {
		return c.Unlabelled
	}
	return class
}

// isAbove reports whether one class needs more protection than another. Nobody knows that of a class that the
// installation does not have, which is a problem of its own.
func (c *classCheck) isAbove(class, other string) bool {
	rank, known := c.Ranks[class]
	limit, otherKnown := c.Ranks[other]
	return known && otherKnown && rank > limit
}

// reads returns what the expression of an agent or an action reads.
func (s *Step) reads() []expressions.Source {
	if s.Kind == AgentStep {
		return s.Input.Sources()
	}
	return s.Params.Sources()
}
