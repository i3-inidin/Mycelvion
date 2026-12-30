// The routing rules of an area (K10 LLD 3.1).

package catalogue

import (
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Rule narrows and orders the models for one task type, for everybody in its area, for a group or for
// one person.
type Rule struct {
	Area  wire.Area      `json:"area"`
	Group string         `json:"group,omitzero"`
	User  wire.Pseudonym `json:"user,omitzero"`
	Task  string         `json:"task"`
	Mode  string         `json:"mode,omitzero"`
	// Allow is nil when the rule allows every model; an empty list allows none.
	Allow        []string `json:"allow,omitzero"`
	Deny         []string `json:"deny,omitzero"`
	QualityFloor *float64 `json:"quality_floor,omitzero"`
}

// Rules are all rules of one area. They change together, so that evidence can name them by one
// revision; an area without rules has revision 0.
type Rules struct {
	Area     wire.Area
	Revision int
	List     []Rule
}

// Names are the identifiers in the catalogue.
type Names struct{ Providers, Models []string }

// has reports whether the catalogue has what a rule names. A misspelt name in a list would otherwise
// deny nothing.
func (n Names) has(subject string) bool {
	if provider, all := strings.CutPrefix(subject, ofProvider); all {
		return slices.Contains(n.Providers, provider)
	}
	return slices.Contains(n.Models, subject)
}

// fault says what does not fit in the rules, or nothing.
func (r Rules) fault(known Names) string {
	for index, rule := range r.List {
		if fault := rule.fault(r.Area, known); fault != "" {
			return fmt.Sprintf("rule %d: %s", index+1, fault)
		}
	}
	return ""
}

// fault says what does not fit in a rule, or nothing.
func (r Rule) fault(area wire.Area, known Names) string {
	if r.Area != area {
		return "names another area"
	}
	if r.Group != "" && r.User != "" {
		return "is for a group or for a person, not for both"
	}
	if model, names := strings.CutPrefix(r.Mode, Fixed); names && !slices.Contains(known.Models, model) {
		return "mode names a model that is not in the catalogue"
	}
	for _, subject := range slices.Concat(r.Allow, r.Deny) {
		if !known.has(subject) {
			return "names a model or provider that is not in the catalogue"
		}
	}
	return ""
}
