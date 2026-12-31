// What the scope of a delegation can be about (K03 LLD 3.2). The patterns are a closed list; K02 refuses
// every other scope before anybody can use it.

package catalogue

import (
	"slices"
	"strings"
)

// pattern is an entry of the section scope_patterns. It has at most one place for a name, in angle
// brackets.
type pattern struct {
	Pattern string `json:"pattern"`
	Covers  struct {
		Entities []string `json:"entity"`
	} `json:"covers"`
}

// Covered returns the types of the resources that a scope covers, by the part behind its mode, e.g.
// space/contracts. It is false for a text that follows no pattern.
func (c *Catalogue) Covered(resource string) ([]string, bool) {
	for _, each := range c.patterns {
		if each.fits(resource) {
			return slices.Clone(each.Covers.Entities), true
		}
	}
	return nil, false
}

// fits reports whether a text follows the pattern. The place for a name is never empty.
func (p pattern) fits(text string) bool {
	before, rest, open := strings.Cut(p.Pattern, "<")
	if !open {
		return text == before
	}
	_, after, _ := strings.Cut(rest, ">")
	name, begins := strings.CutPrefix(text, before)
	name, ends := strings.CutSuffix(name, after)
	return begins && ends && name != ""
}
