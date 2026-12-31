// Package testsets describes what the assistant is asked and what has to come of it (K15 LLD 4.1).
package testsets

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Class is a class of questions, each with its own times (ADR-0040).
type Class string

// The classes.
const (
	Simple  Class = "simple"
	Complex Class = "complex"
)

// Set is a test set of one area.
type Set struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Area    string `json:"area"`
	Cases   []Case `json:"cases"`
}

// Case is a question of a test person with what has to come of it.
type Case struct {
	Name     string `json:"name"`
	Class    Class  `json:"question_class"`
	Person   string `json:"person"`
	Question string `json:"question"`
	Language string `json:"language,omitzero"`
	// Spaces are the knowledge spaces the question is limited to; without any it is not.
	Spaces []string `json:"spaces,omitzero"`
	Expect Expected `json:"expect"`
	// HiddenFrom are the test people who must not get the answer.
	HiddenFrom []string `json:"hidden_from,omitzero"`
}

// Expected is an answer or an abstention.
type Expected struct {
	Claims []Claim `json:"claims,omitzero"`
	// Never are phrases that no claim may contain.
	Never []string `json:"never,omitzero"`
	// Abstains are the reasons for which the assistant may decline. There are none with an answer.
	Abstains []string `json:"abstains,omitzero"`
}

// Claim has to be in an answer.
type Claim struct {
	// Says are phrases of which one stands in the claim.
	Says []string `json:"says"`
	// Cites are sources, by title or link, of which one stands behind the claim.
	Cites []string `json:"cites"`
}

// Question is a case that one person asks.
type Question struct {
	Case   Case
	Person string
	// Hidden says that the person must not get the answer.
	Hidden bool
}

// Questions returns the cases in their order, each with the people from whom its answer is hidden
// after the one who may have it.
func (s Set) Questions() []Question {
	var all []Question
	for _, each := range s.Cases {
		all = append(all, Question{Case: each, Person: each.Person})
		for _, stranger := range each.HiddenFrom {
			all = append(all, Question{Case: each, Person: stranger, Hidden: true})
		}
	}
	return all
}

// People returns everybody who asks, in alphabetical order.
func (s Set) People() []string {
	var all []string
	for _, each := range s.Questions() {
		all = append(all, each.Person)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Content returns a hash of everything a case says. Two runs can be compared where it is the same.
func (c Case) Content() (wire.Hash, error) {
	text, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("case %s: %w", c.Name, err)
	}
	return wire.SHA256(text), nil
}

// Check finds what the contract of the configuration cannot say: names that stand for two things, a
// person who both may and may not have an answer, and phrases that would be found everywhere.
func Check(sets []Set) error {
	names := map[string]bool{}
	for _, set := range sets {
		if names[set.Name] {
			return fmt.Errorf("two test sets have the name %s", set.Name)
		}
		names[set.Name] = true
		cases := map[string]bool{}
		for _, each := range set.Cases {
			if cases[each.Name] {
				return fmt.Errorf("test set %s: two cases have the name %s", set.Name, each.Name)
			}
			cases[each.Name] = true
			if err := each.check(); err != nil {
				return fmt.Errorf("test set %s, case %s: %w", set.Name, each.Name, err)
			}
		}
	}
	return nil
}

// check looks at one case.
func (c Case) check() error {
	if slices.Contains(c.HiddenFrom, c.Person) {
		return fmt.Errorf("the answer is hidden from %s, who shall get it", c.Person)
	}
	phrases := slices.Clone(c.Expect.Never)
	for _, claim := range c.Expect.Claims {
		phrases = append(phrases, claim.Says...)
	}
	for _, phrase := range phrases {
		if strings.TrimSpace(Words(phrase)) == "" {
			return fmt.Errorf("the phrase %q has no word", phrase)
		}
	}
	return nil
}

// Words returns the words and numbers of a text in lower case with a space around each of them. So one
// text can be looked for in another without its signs, and only whole words are found.
func Words(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	return " " + strings.Join(words, " ") + " "
}
