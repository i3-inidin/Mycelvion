// Texts for JSON schemas: by format, by pattern, by length.

package sample

import (
	"regexp/syntax"
	"strings"
)

// formats are texts for the formats the contracts use.
var formats = map[string]string{
	"date":          "2026-01-02",
	"date-time":     "2026-01-02T03:04:05.006Z",
	"duration":      "PT1H",
	"email":         "someone@example.org",
	"uri":           "https://example.org/sample",
	"uri-reference": "/sample",
}

const (
	// alphabet is the order in which a character of a class is chosen.
	alphabet = "abcdefghijklmnopqrstuvwxyz1234567890ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	// maxExtra bounds how long an open repetition gets to reach a minimum length.
	maxExtra = 128
)

// text makes a text. Format, pattern and length can hold at the same time, so every candidate is
// checked against all of them.
func (m maker) text(all parts) any {
	atLeast := 1
	var patterns []string
	for _, part := range all {
		if part.Format != nil && m.variant == 0 && all.accept(formats[part.Format.Name]) {
			return formats[part.Format.Name]
		}
		if part.Pattern != nil {
			patterns = append(patterns, part.Pattern.String())
		}
		if part.MinLength != nil {
			atLeast = max(atLeast, *part.MinLength)
		}
	}
	for _, pattern := range patterns {
		for extra := 0; extra <= maxExtra; extra = 2*extra + 1 {
			if candidate, valid := matching(pattern, extra, m.variant); valid && all.accept(candidate) {
				return candidate
			}
		}
	}
	return strings.Repeat(string(alphabet[m.variant%len(alphabet)]), atLeast)
}

// matching returns a text for a pattern. Extra is how often a repetition runs beyond its minimum.
func matching(pattern string, extra, variant int) (string, bool) {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return "", false
	}
	written := writer{extra: extra, variant: variant}
	written.node(tree)
	return written.text.String(), true
}

// writer writes a text that a pattern matches.
type writer struct {
	text           strings.Builder
	extra, variant int
}

// node writes a part of the pattern. Anchors and empty matches write nothing.
func (w *writer) node(node *syntax.Regexp) {
	switch node.Op {
	case syntax.OpLiteral:
		w.text.WriteString(string(node.Rune))
	case syntax.OpCharClass:
		w.text.WriteRune(w.choose(node.Rune))
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		w.text.WriteByte(alphabet[w.variant%len(alphabet)])
	case syntax.OpCapture, syntax.OpConcat:
		for _, part := range node.Sub {
			w.node(part)
		}
	case syntax.OpAlternate:
		w.node(node.Sub[w.variant%len(node.Sub)])
	case syntax.OpStar:
		w.repeat(node.Sub[0], w.extra)
	case syntax.OpPlus:
		w.repeat(node.Sub[0], 1+w.extra)
	case syntax.OpQuest:
		w.repeat(node.Sub[0], min(w.extra, 1))
	case syntax.OpRepeat:
		times := node.Min + w.extra
		if node.Max >= 0 {
			times = min(times, node.Max)
		}
		w.repeat(node.Sub[0], times)
	}
}

// repeat writes a part several times.
func (w *writer) repeat(node *syntax.Regexp, times int) {
	for range times {
		w.node(node)
	}
}

// choose returns a character of a class, given as pairs of first and last.
func (w *writer) choose(class []rune) rune {
	for index := range alphabet {
		candidate := rune(alphabet[(index+w.variant)%len(alphabet)])
		for pair := 0; pair < len(class); pair += 2 {
			if class[pair] <= candidate && candidate <= class[pair+1] {
				return candidate
			}
		}
	}
	return class[0]
}
