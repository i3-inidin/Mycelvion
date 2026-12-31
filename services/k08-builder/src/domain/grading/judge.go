// The part of a judge in the result of a test (K08 LLD 4.3). A judge is a model that looks at the rubrics of a
// case, after all other checks.

package grading

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// longest is the number of letters that a report keeps of the words of a judge.
const longest = 2000

// Question is what a judge gets for a rubric. The rubric comes from whoever answers for the case. The other two
// texts are JSON documents and only data, whatever they say.
type Question struct {
	Rubric string
	// Given is what the agent had in the test, and Transcript what it did.
	Given      jsontext.Value
	Transcript jsontext.Value
}

// Opinion is what a judge says about a rubric.
type Opinion struct {
	// Score is 1 to 5, or 0 when there is no usable opinion; the words say why then.
	Score int
	Words string
	Cost  float64
}

// Ask returns the question about a rubric of a case. The judge does not see what else the case expects.
func Ask(about suites.Case, place int, transcript jsontext.Value) (Question, error) {
	given, err := json.Marshal(struct {
		Input    suites.Input    `json:"input"`
		Fixtures suites.Fixtures `json:"fixtures,omitzero"`
	}{about.Input, about.Fixtures})
	if err != nil {
		return Question{}, fmt.Errorf("case %s for a judge: %w", about.ID, err)
	}
	return Question{Rubric: about.Expect[place].Rubric, Given: given, Transcript: transcript}, nil
}

// Rubric returns the place of the next check for a judge, if there is one. A test that has failed already is not
// worth the costs, and nobody can judge one that did not come to its end.
func (f *Finding) Rubric(expected []suites.Check) (place int, left bool) {
	if f.Reason != "" || f.Undisputed() {
		return 0, false
	}
	before := 0
	for index, check := range expected {
		if check.Kind != suites.Rubric {
			continue
		}
		if before == f.Judged {
			return index, true
		}
		before++
	}
	return 0, false
}

// Undisputed reports whether the test has failed whatever a judge says.
func (f *Finding) Undisputed() bool {
	return f.Result == Failed && (f.Reason != "" || slices.ContainsFunc(f.Checks, func(each Checked) bool {
		return each.Result == Failed && each.Score == 0
	}))
}

// With returns the finding with the opinion of a judge about the check at a place of its case.
func (f Finding) With(check suites.Check, place int, said Opinion) Finding {
	f.Checks = slices.Clone(f.Checks)
	words := []rune(said.Words)
	made := Checked{
		Check: check.Name(), Result: Passed, Score: said.Score, Detail: string(words[:min(len(words), longest)]),
	}
	switch {
	case said.Score == 0:
		made.Result = Inconclusive
	case said.Score < check.Threshold:
		made.Result = Failed
	}
	f.Checks[place] = made
	f.Judged, f.Cost, f.Result = f.Judged+1, f.Cost+said.Cost, Together(f.Checks)
	return f
}
