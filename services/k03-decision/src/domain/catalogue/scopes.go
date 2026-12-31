// What the scope of a delegation covers (K03 LLD 3.2). The patterns are a closed list of the catalogues.

package catalogue

import "strings"

// Whose resources a scope can cover.
const (
	// Self is the principal.
	Self = "self"
	// Team are the people who report to the principal.
	Team = "team"
)

// Cover says which resources a scope covers, whatever is done with them.
type Cover struct {
	// Entities are the types of these resources.
	Entities []string
	// Kind is the only kind of target; empty for every kind.
	Kind string
	// Space is the only knowledge space, with the documents of its sources; empty for every space.
	Space string
	// Owner is Self or Team, or something else if K03 does not compare it.
	Owner string
}

// pattern is an entry of the sections scope_patterns and package_scope_patterns. It has at most one place
// for a name, in angle brackets.
type pattern struct {
	Pattern string `json:"pattern"`
	// Form is the pattern in the section for packages.
	Form   string `json:"form"`
	Covers struct {
		Entities []string `json:"entity"`
		Kind     string   `json:"kind"`
		Space    string   `json:"id"`
		Owner    string   `json:"owner"`
	} `json:"covers"`
}

// Cover returns what a scope covers by the part behind its mode, e.g. space/contracts. It is false for a
// text that fits no pattern.
func (c *Catalogues) Cover(text string) (Cover, bool) {
	for _, each := range c.patterns {
		if name, fits := each.match(text); fits {
			return each.cover(name), true
		}
	}
	return Cover{}, false
}

// match returns the name in the place of the angle brackets.
func (p pattern) match(text string) (string, bool) {
	before, rest, isOpen := strings.Cut(p.Pattern+p.Form, "<")
	if !isOpen {
		return "", text == before
	}
	_, after, _ := strings.Cut(rest, ">")
	name, starts := strings.CutPrefix(text, before)
	name, ends := strings.CutSuffix(name, after)
	return name, starts && ends && name != ""
}

// cover returns what the pattern covers with a name in it.
func (p pattern) cover(name string) Cover {
	fill := func(text string) string {
		if strings.HasPrefix(text, "<") {
			return name
		}
		return text
	}
	return Cover{
		Entities: p.Covers.Entities, Kind: fill(p.Covers.Kind), Space: fill(p.Covers.Space), Owner: p.Covers.Owner,
	}
}
