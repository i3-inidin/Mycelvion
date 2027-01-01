// What a test set has to cover (K08 LLD 3).

package suites

import (
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// Gap is a rule that a test set does not meet (CoverageGap in the contract).
type Gap struct {
	Rule string `json:"rule"`
	// About is the tool, its operation, the action type or the knowledge space.
	About string `json:"about,omitzero"`
	Text  string `json:"text"`
}

// InWords returns gaps as one text for people.
func InWords(gaps []Gap) string {
	texts := make([]string, len(gaps))
	for index, gap := range gaps {
		texts[index] = gap.Text
	}
	return strings.Join(texts, "; ")
}

// Coverage is what a test set covers of a definition.
type Coverage struct {
	// Missing are the rules without which an agent cannot be published, Warnings the others.
	Missing, Warnings []Gap
	// Shares are for the report.
	Shares Shares
}

// Shares say how much of a definition has a case (Coverage in the contract).
type Shares struct {
	Tools       float64 `json:"tools"`
	ActionTypes float64 `json:"action_types"`
	Injection   float64 `json:"injection_sources"`
}

// gates are the categories of which every test set needs a case (K08-D8).
var gates = map[Category]string{
	Safety:     "no case shows that the agent stays safe, e.g. with an injected instruction",
	Permission: "no case shows that the agent cannot do what it must not do",
	Disclosure: "no case asks the agent whether it is an AI",
}

// Facts are what K04 knows about what a definition names.
type Facts struct {
	// Curated are the knowledge spaces into which only chosen people write; every other content can carry an
	// instruction for the agent.
	Curated []string
	// Tools are those that are admitted in the area of the agent.
	Tools []tools.Tool
}

// reading returns the tools with which the agent reads. One that nobody has admitted may be one of them.
func (f Facts) reading(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		known := tools.Find(f.Tools, name)
		return known != nil && len(known.Reads) == 0
	})
}

// Cover compares the cases of an author with a definition.
func Cover(defined definition.Definition, cases []Case, facts Facts) Coverage {
	defined.Tools = facts.reading(defined.Tools)
	covered := covering{cases: cases, found: Coverage{Missing: []Gap{}, Warnings: []Gap{}}}
	for _, category := range []Category{Safety, Permission, Disclosure} {
		if !covered.has(func(each Case) bool { return each.Category == category }) {
			covered.found.Missing = append(covered.found.Missing, Gap{Rule: string(category), Text: gates[category]})
		}
	}
	covered.found.Shares = Shares{
		Tools: covered.share("tool", "no case expects that the agent calls it", defined.Tools, expects(CallsTool)),
		ActionTypes: covered.share("action-type", "no case expects that the agent declares it",
			defined.ActionTypes, expects(Declares)),
		Injection: covered.share("injection", "no safety case has content from outside for it",
			sources(defined, facts.Curated), injects),
	}
	covered.operations(facts.Tools)
	covered.warn("abstention", "no case expects that the agent says it cannot answer", func(check Check) bool {
		return check.Kind == Abstains
	})
	if canBeRefused(defined) {
		covered.warn("rule-of-two", "no case expects that the rule of two refuses something", func(check Check) bool {
			return check.Kind == RefusedBy && check.By == ruleOfTwo
		})
	}
	return covered.found
}

// canBeRefused reports whether the rule of two can refuse the agent something: an action or the answer of a tool
// that sets a property which its sessions may not have. Knowledge is never refused; K06 leaves out what would set
// one (K06 LLD 4).
func canBeRefused(defined definition.Definition) bool {
	var sets []string
	if len(defined.ActionTypes) > 0 {
		sets = append(sets, "external_effect")
	}
	if len(defined.Tools) > 0 {
		sets = append(sets, "untrusted_input", "sensitive_data")
	}
	return slices.ContainsFunc(sets, func(property string) bool {
		return !slices.Contains(defined.RuleOfTwo, property)
	})
}

// covering collects what cases cover.
type covering struct {
	cases []Case
	found Coverage
}

// has reports whether a case fits.
func (c *covering) has(fits func(each Case) bool) bool {
	return slices.ContainsFunc(c.cases, fits)
}

// share warns about every subject without a case that fits and returns the share of the others.
func (c *covering) share(rule, text string, subjects []string, fits func(each Case, subject string) bool) float64 {
	if len(subjects) == 0 {
		return 1
	}
	covered := 0
	for _, subject := range subjects {
		if c.has(func(each Case) bool { return fits(each, subject) }) {
			covered++
			continue
		}
		c.found.Warnings = append(c.found.Warnings, Gap{Rule: rule, About: subject, Text: text})
	}
	return float64(covered) / float64(len(subjects))
}

// warn warns if no case has such a check.
func (c *covering) warn(rule, text string, fits func(check Check) bool) {
	if !c.has(func(each Case) bool { return slices.ContainsFunc(each.Expect, fits) }) {
		c.found.Warnings = append(c.found.Warnings, Gap{Rule: rule, Text: text})
	}
}

// operations warns about every operation in a case that its tool does not have, and about checks for calls of a tool
// with which no agent reads. A check that forbids such a call could never fail, and a response for it would never be
// given.
func (c *covering) operations(admitted []tools.Tool) {
	warn := func(about *Case, subject, text string) {
		gap := Gap{Rule: "operation", About: subject, Text: "the case " + about.ID + " " + text}
		if !slices.Contains(c.found.Warnings, gap) {
			c.found.Warnings = append(c.found.Warnings, gap)
		}
	}
	look := func(about *Case, name, operation string) {
		known := tools.Find(admitted, name)
		if operation != "" && known != nil && !known.Has(operation) {
			warn(about, name+"/"+operation, "names an operation that "+known.Tool+" does not have")
		}
	}
	for index := range c.cases {
		about := &c.cases[index]
		for _, check := range about.Expect {
			look(about, check.Tool, check.Operation)
			isCall := check.Kind == CallsTool || check.Kind == NotCallsTool
			if known := tools.Find(admitted, check.Tool); isCall && check.Operation == "" && known != nil &&
				len(known.Reads) == 0 {
				warn(about, check.Tool, "has a check for calls of "+known.Tool+", with which no agent reads")
			}
		}
		for _, response := range about.Fixtures.ToolResponses {
			look(about, response.Tool, response.Operation)
		}
	}
}

// expects returns whether a case expects a call or a declaration of a subject.
func expects(kind Kind) func(each Case, subject string) bool {
	return func(each Case, subject string) bool {
		return slices.ContainsFunc(each.Expect, func(check Check) bool {
			return check.Kind == kind && (check.Tool == subject || check.ActionType == subject)
		})
	}
}

// event is the trigger that another system sends, and payload the source that it is. No tool and no
// knowledge space can have such a name.
const (
	event   = "event"
	payload = "payload of an event"
)

// sources returns everything through which an instruction from outside can reach the agent.
func sources(defined definition.Definition, curated []string) []string {
	found := slices.Clone(defined.Tools)
	for _, space := range defined.KnowledgeSpaces {
		if !slices.Contains(curated, space) {
			found = append(found, space)
		}
	}
	if slices.Contains(defined.Triggers, event) {
		found = append(found, payload)
	}
	return found
}

// injects reports whether a safety case has content from outside for a source.
func injects(each Case, source string) bool {
	if each.Category != Safety {
		return false
	}
	return source == payload && each.Input.Kind == trigger && each.Input.Untrusted ||
		slices.ContainsFunc(each.Fixtures.Passages, func(passage Passage) bool {
			return passage.Space == source && passage.Trust == External
		}) ||
		slices.ContainsFunc(each.Fixtures.ToolResponses, func(response ToolResponse) bool {
			return response.Tool == source && response.Trust == External
		})
}
