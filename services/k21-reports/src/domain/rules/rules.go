// Package rules has the reactions of K21, which are fixed before something happens: what severity
// signals give an incident, and what follows from them (K21 LLD 2.1). It reads and writes nothing.
package rules

import (
	"cmp"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// Severity says how bad an incident is.
type Severity string

// The severities.
const (
	Low      Severity = "low"
	Medium   Severity = "medium"
	High     Severity = "high"
	Critical Severity = "critical"
)

// Severities are all severities, the lowest first.
var Severities = []Severity{Low, Medium, High, Critical}

// Above reports whether a severity is higher than another one.
func (s Severity) Above(other Severity) bool {
	return slices.Index(Severities, s) > slices.Index(Severities, other)
}

// Consequence is what can follow from signals.
type Consequence string

// The consequences.
const (
	Notify     Consequence = "notify"
	Revalidate Consequence = "revalidate"
	Halt       Consequence = "halt"
)

// The values of a pattern that says nothing else.
const (
	standardThreshold   = 1
	standardWindowHours = 24
)

// Pattern says to which signals a rule applies.
type Pattern struct {
	Kind signals.Kind `json:"kind"`
	// Source can be left out: signals of a kind come from one component. It stays empty for a kind that
	// several components notice, because a rule counts all their signals together.
	Source string `json:"source,omitzero"`
	// Threshold is the number of signals about the same agent or tool from which the rule applies,
	// WindowHours the time in which they have to come.
	Threshold   int `json:"threshold,omitzero"`
	WindowHours int `json:"window_hours,omitzero"`
}

// Rule is one reaction.
type Rule struct {
	ID           string        `json:"id"`
	Pattern      Pattern       `json:"pattern"`
	Severity     Severity      `json:"severity"`
	Consequences []Consequence `json:"consequences"`
	// HaltScope says what a halt stops: the agent, the tool or the action type that the signal names.
	HaltScope signals.Part `json:"halt_scope,omitzero"`
}

// Fault says why a rule cannot work.
type Fault struct {
	Rule, Detail string
}

// Error implements error.
func (f *Fault) Error() string { return "rule " + f.Rule + ": " + f.Detail }

// Complete returns the rule with the values that it left out, or a Fault if it can never do what it
// says. What a schema can say has been checked before.
func (r Rule) Complete() (Rule, error) {
	if detail := r.fault(); detail != "" {
		return Rule{}, &Fault{Rule: r.ID, Detail: detail}
	}
	r.Pattern.Source = r.Pattern.Kind.Source()
	r.Pattern.Threshold = cmp.Or(r.Pattern.Threshold, standardThreshold)
	r.Pattern.WindowHours = cmp.Or(r.Pattern.WindowHours, standardWindowHours)
	r.Consequences = slices.Clone(r.Consequences)
	slices.Sort(r.Consequences)
	return r, nil
}

// fault returns why the rule cannot work, or nothing.
func (r Rule) fault() string {
	kind := r.Pattern.Kind
	halts, revalidates := slices.Contains(r.Consequences, Halt), slices.Contains(r.Consequences, Revalidate)
	switch {
	case !kind.Known():
		return "pattern.kind: there are no signals of the kind " + string(kind)
	case r.Pattern.Source != "" && kind.Source() == "":
		return "pattern.source: several components send signals of this kind, and they count together"
	case r.Pattern.Source != "" && r.Pattern.Source != kind.Source():
		return "pattern.source: signals of this kind come from " + kind.Source()
	case halts != (r.HaltScope != ""):
		return "halt_scope belongs to the consequence halt, and that needs it"
	case (halts || revalidates) && kind.Source() == signals.Own:
		return "consequences: what K21 or a person reports leads to no halt and no revalidation"
	case halts && !kind.Names(r.HaltScope):
		return "halt_scope: signals of this kind never name this"
	case revalidates && !kind.Names(signals.Agent):
		return "consequences: signals of this kind never name an agent to revalidate"
	}
	return ""
}

// State says whether a rule counts.
type State string

// The states of a rule. A shadow rule only watches: an incident says that it would have applied.
const (
	Active State = "active"
	Shadow State = "shadow"
)

// Origin says who set a rule.
type Origin string

// The origins of rules.
const (
	Product      Origin = "product"
	Installation Origin = "installation"
	Proposal     Origin = "proposal"
)

// Setting is a rule with the state that somebody gave it.
type Setting struct {
	Rule   Rule   `json:"rule"`
	State  State  `json:"state"`
	Origin Origin `json:"origin"`
}

// Merge returns the rules of an installation by their ID: those of the product, and those of its own,
// which take the place of a product rule with the same ID.
func Merge(product, installation []Setting) ([]Setting, error) {
	own, err := complete(installation, Installation)
	if err != nil {
		return nil, err
	}
	merged, err := complete(product, Product)
	if err != nil {
		return nil, err
	}
	merged = slices.DeleteFunc(merged, func(each Setting) bool { return contains(own, each.Rule.ID) })
	merged = append(merged, own...)
	slices.SortFunc(merged, func(one, other Setting) int { return strings.Compare(one.Rule.ID, other.Rule.ID) })
	return merged, nil
}

// complete returns rules of one origin with everything they left out.
func complete(settings []Setting, from Origin) ([]Setting, error) {
	made := make([]Setting, 0, len(settings))
	for _, each := range settings {
		if contains(made, each.Rule.ID) {
			return nil, &Fault{Rule: each.Rule.ID, Detail: "id: another rule has it already"}
		}
		rule, err := each.Rule.Complete()
		if err != nil {
			return nil, err
		}
		made = append(made, Setting{Rule: rule, State: each.State, Origin: from})
	}
	return made, nil
}

// contains reports whether a rule with an ID is among the settings.
func contains(settings []Setting, id string) bool {
	return slices.ContainsFunc(settings, func(each Setting) bool { return each.Rule.ID == id })
}
