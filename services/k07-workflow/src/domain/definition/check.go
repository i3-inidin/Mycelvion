// What the contract cannot say about a definition (K07 LLD 2.1): its order, its names and its times. The
// expressions are checked last, because the order says what they can read.

package definition

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// attestation is the only purpose for which records of confirmations leave the platform (K07 LLD 5.1).
const attestation = "compliance-attestation"

// gap is where a value goes in a template.
var gap = regexp.MustCompile(`\{([a-z][a-z0-9_]{0,63})\}`)

// check returns what is wrong with a definition that its contract allows.
func (d *Definition) check() Problems {
	var found Problems
	d.checkTrigger(&found)
	d.checkFields(&found)
	d.checkOrder(&found)
	for _, step := range d.Steps {
		d.checkNames(step, &found)
		step.checkTimes(&found)
		d.checkCampaign(step, &found)
	}
	for _, name := range names(d.Templates) {
		d.Templates[name].check("/templates/"+name, &found)
	}
	if len(found) == 0 {
		d.checkExpressions(&found)
	}
	return found
}

// checkTrigger checks a definition for hand-overs. Its runs act for nobody: they show a case to people
// (K07 LLD 3.2).
func (d *Definition) checkTrigger(found *Problems) {
	if d.Trigger == nil {
		return
	}
	if len(d.Inputs) > 0 {
		found.add("/inputs", "the event of the trigger gives them")
	}
	for _, step := range d.Steps {
		if step.Kind != WaitStep && (step.Kind != TaskStep || step.Assignee.Group == "") {
			found.add(step.place, "after a hand-over there are only waits and tasks for groups")
		}
	}
}

// checkFields checks whatever describes values.
func (d *Definition) checkFields(found *Problems) {
	for _, name := range names(d.Inputs) {
		d.Inputs[name].check("/inputs/"+name, found)
	}
	for _, name := range names(d.Schemas) {
		d.Schemas[name].check("/schemas/"+name, true, found)
	}
	for _, name := range names(d.Forms) {
		d.Forms[name].check("/forms/"+name, false, found)
	}
}

// checkOrder checks that every way leads forward and that every step can be reached. So every run comes to
// its end.
func (d *Definition) checkOrder(found *Problems) {
	reached := map[string]bool{d.Steps[0].ID: true}
	for index, step := range d.Steps {
		if d.position[step.ID] != index {
			found.add(step.place+"/id", "an earlier step has the same ID")
			continue
		}
		if !reached[step.ID] {
			found.add(step.place, "no way leads to this step")
		}
		for _, way := range step.ways() {
			target, known := d.position[way.to]
			switch {
			case way.to == End:
			case !known:
				found.add(step.place+"/"+way.member, "there is no step "+way.to)
			case target <= index:
				found.add(step.place+"/"+way.member, "leads back, but a run goes only forward")
			case reached[step.ID]:
				reached[way.to] = true
			}
		}
	}
}

// checkNames checks that what a step names is there.
func (d *Definition) checkNames(step *Step, found *Problems) {
	expect := func(member, name string, known bool) {
		if name != "" && !known {
			found.add(step.place+member, "there is no "+name)
		}
	}
	_, known := d.Schemas[step.Extracts.Name()]
	expect("/extraction_schema", step.Extracts.Name(), known)
	_, known = d.Forms[step.Form.Name()]
	expect("/form", step.Form.Name(), known)
	_, known = d.Forms[step.MemberTask.Form.Name()]
	expect("/member_task/form", step.MemberTask.Form.Name(), known)
	template, known := d.Templates[step.Template]
	expect("/template", step.Template, known)
	if !known {
		return
	}
	gaps := template.gaps()
	for _, name := range gaps {
		if _, given := step.Values[name]; !given {
			found.add(step.place+"/values", "the template needs a value for "+name)
		}
	}
	for _, name := range names(step.Values) {
		if !slices.Contains(gaps, name) {
			found.add(step.place+"/values/"+name, "the template has no place for it")
		}
	}
}

// checkTimes checks how long everything in a step takes.
func (s *Step) checkTimes(found *Problems) {
	times := map[string]Span{"/timeout": s.Timeout, "/duration": s.Duration, "/deadline": s.Deadline}
	for index, after := range s.Reminders {
		times["/reminders/"+strconv.Itoa(index)] = after
	}
	for _, member := range names(times) {
		if times[member] == noSpan {
			found.add(s.place+member, "a time is between a second and 90 days")
		}
	}
	if s.Kind == TaskStep && s.Else != "" && s.Timeout == 0 {
		found.add(s.place+"/else", "without a timeout the run never goes there")
	}
}

// checkCampaign checks that every reminder comes before the end of a campaign, and what the confirmations of
// its members are recorded for (K07 LLD 5.1).
func (d *Definition) checkCampaign(step *Step, found *Problems) {
	if len(step.Reminders) > 0 && step.Deadline == 0 {
		found.add(step.place+"/reminders", "without a deadline they have no end")
	}
	for index, after := range step.Reminders {
		if step.Deadline > 0 && after >= step.Deadline {
			found.add(step.place+"/reminders/"+strconv.Itoa(index), "comes only when the deadline is over")
		}
	}
	if len(step.MemberTask.RecordTo) > 0 && d.Purpose != attestation {
		found.add(step.place+"/member_task/record_to", "is only for the purpose "+attestation)
	}
}

// whole returns all that the message says.
func (m Message) whole() string { return m.Subject + "\n" + m.Text }

// gaps returns the names of the values that a template needs.
func (t Template) gaps() []string {
	found := map[string]bool{}
	for _, message := range t {
		for _, match := range gap.FindAllStringSubmatch(message.whole(), -1) {
			found[match[1]] = true
		}
	}
	return names(found)
}

// check checks that the message says the same in every language, as far as a program can see it.
func (t Template) check(place string, found *Problems) {
	gaps := t.gaps()
	for _, language := range names(t) {
		alone := Template{language: t[language]}
		if !slices.Equal(alone.gaps(), gaps) {
			found.add(place+"/"+language, "other languages have other places for values")
		}
		if strings.ContainsAny(gap.ReplaceAllString(t[language].whole(), ""), "{}") {
			found.add(place+"/"+language, "a brace is only for the name of a value, e.g. {name}")
		}
	}
}

// names returns the names in a map in alphabetical order, so that the same definition has the same problems
// in the same order.
func names[V any](of map[string]V) []string {
	return slices.Sorted(maps.Keys(of))
}
