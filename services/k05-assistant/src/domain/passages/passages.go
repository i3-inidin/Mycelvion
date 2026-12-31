// Package passages has what K09 released for a question: pieces of originals and statements, with what
// is known about them (K05 LLD 2.1 and 2.3).
package passages

import (
	"cmp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

// quoteLength is how many characters of a passage a person sees below an answer.
const quoteLength = 1000

// smoothing keeps the first places of one list from outweighing everything that several lists have
// (reciprocal rank fusion with its usual constant).
const smoothing = 60

// Kind says how one statement relates to another.
type Kind string

// The relations that matter for an answer. K09 has more; they say nothing about which one is right.
const (
	Contradicts Kind = "contradicts"
	Replaces    Kind = "replaces"
)

// Relation leads from a statement to another one.
type Relation struct {
	Kind      Kind
	Statement wire.ID
}

// Passage is a piece of a source that the person may read, released for this question.
type Passage struct {
	ID   wire.ID
	Text string
	// Original is the object the passage is from; for a statement the statement itself.
	Original wire.ID
	Title    string
	// Source is the kind of source it comes from, as K09 names it, e.g. graph.
	Source string
	Link   string
	// Statement says that K09 keeps the text itself, with a status and relations. Everything else is
	// from an original of a source system.
	Statement bool
	Status    answers.Status
	Relations []Relation
	// Class is the data class.
	Class      string
	Route      string
	Modified   wire.Timestamp
	ValidUntil wire.Timestamp
	Evidence   wire.EvidenceRef
}

// Citation returns the passage as an answer cites it.
func (p *Passage) Citation() answers.Citation {
	return answers.Citation{
		Passage: p.ID, Original: p.Original, Title: p.Title, Link: p.Link, Quote: beginning(p.Text, quoteLength),
		Status: p.Status, Route: p.Route, Modified: p.Modified, ValidUntil: p.ValidUntil, Evidence: p.Evidence,
	}
}

// Described returns the text with what is known about it in a line in front, for a model that reads it on
// a day.
func (p *Passage) Described(today time.Time) string {
	known := "original"
	if p.Statement {
		known = "statement, status " + string(p.Status)
	}
	if !p.Modified.IsZero() {
		known += ", changed on " + p.Modified.Format(time.DateOnly)
	}
	if !p.ValidUntil.IsZero() {
		known += ", valid until " + p.ValidUntil.Format(time.DateOnly)
		if !p.Valid(today) {
			known += ", which is over"
		}
	}
	return "[" + known + "]\n" + p.Text
}

// Valid reports whether the validity has not ended. An original has none.
func (p *Passage) Valid(now time.Time) bool {
	return p.ValidUntil.IsZero() || now.Before(p.ValidUntil.Time)
}

// Is reports whether the passage is from a statement that another one names.
func (p *Passage) Is(statement wire.ID) bool { return p.Statement && p.Original == statement }

// beginning returns so many characters of a text.
func beginning(text string, most int) string {
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	return string([]rune(text)[:most-1]) + "…"
}

// Merge puts several lists together, each with its best passage first. What several lists have near
// the top comes first; every passage is there once.
func Merge(lists ...[]Passage) []Passage {
	var merged []Passage
	points := map[wire.ID]float64{}
	for _, list := range lists {
		for place, passage := range list {
			if _, known := points[passage.ID]; !known {
				merged = append(merged, passage)
			}
			points[passage.ID] += 1 / float64(smoothing+place+1)
		}
	}
	slices.SortStableFunc(merged, func(a, b Passage) int { return cmp.Compare(points[b.ID], points[a.ID]) })
	return merged
}

// Best returns the first passages of a list, at most so many and together at most so many characters. One
// that does not fit is left out, and the next ones may still fit.
func Best(list []Passage, most, characters int) []Passage {
	var chosen []Passage
	for _, passage := range list {
		length := utf8.RuneCountInString(passage.Text)
		if len(chosen) == most {
			break
		}
		if length <= characters {
			chosen = append(chosen, passage)
			characters -= length
		}
	}
	return chosen
}
