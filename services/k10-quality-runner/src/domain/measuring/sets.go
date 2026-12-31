// Package measuring finds out how good the models are at the task types, with the test sets of the
// product (K10 LLD 5.2).
package measuring

import (
	"embed"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"unicode"
)

//go:embed sets/*.json
var files embed.FS

// Set is a test set: questions of one task type whose right answers are known. A set that changes needs
// the next version, because its results cannot be compared with those of the last one.
type Set struct {
	Task    string `json:"task"`
	Version int    `json:"version"`
	// Instructions come before every question.
	Instructions string `json:"instructions"`
	// Longest is how many words an answer may have; 0 allows any number.
	Longest int    `json:"longest,omitzero"`
	Cases   []Case `json:"cases"`
}

// Case is one question, and how to tell whether an answer is right.
type Case struct {
	Name     string   `json:"name"`
	Passages []string `json:"passages,omitzero"`
	Question string   `json:"question"`
	// Says is what the answer has to say; of each list one form is enough.
	Says [][]string `json:"says"`
	// Never is what no right answer says.
	Never []string `json:"never,omitzero"`
}

// Sets returns the test sets that come with the product, one per task type.
func Sets() ([]Set, error) {
	names, err := fs.Glob(files, "sets/*.json")
	if err != nil {
		return nil, fmt.Errorf("find the test sets: %w", err)
	}
	sets := make([]Set, len(names))
	for index, name := range names {
		text, err := files.ReadFile(name)
		if err == nil {
			err = json.Unmarshal(text, &sets[index], json.RejectUnknownMembers(true))
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
	}
	return sets, nil
}

// Name returns what the results of the set are kept under, e.g. answer@1.
func (s Set) Name() string {
	return fmt.Sprintf("%s@%d", s.Task, s.Version)
}

// question returns what a model is asked for a case.
func (s Set) question(each Case) Question {
	return Question{Task: s.Task, Instructions: s.Instructions, Text: each.Question, Passages: each.Passages}
}

// right reports whether an answer is right: it is whole and not too long, and says everything it has
// to and nothing it must not.
func (s Set) right(each Case, answer Answer) bool {
	said := words(answer.Text)
	if answer.Finish != finished || (s.Longest > 0 && len(strings.Fields(said)) > s.Longest) {
		return false
	}
	isSaid := func(form string) bool { return strings.Contains(said, words(form)) }
	for _, forms := range each.Says {
		if !slices.ContainsFunc(forms, isSaid) {
			return false
		}
	}
	return !slices.ContainsFunc(each.Never, isSaid)
}

// words brings a text into the form in which answers are compared: only its words and numbers, in lower
// case, with a space around each. So 14 is not found in 2014, and 08:05 is the same as 08.05.
func words(text string) string {
	isBetween := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), isBetween), " ") + " "
}
