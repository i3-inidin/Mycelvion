// The report of a run, and the state that follows from it (K08 LLD 4).

package runs

import (
	"maps"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/tools"
)

// Report is what all tests of a run have shown (Report in the contract).
type Report struct {
	// The hashes say what was tested. They are in the report because its proof has only the hash of it.
	ManifestHash wire.Hash `json:"manifest_hash"`
	SuiteHash    wire.Hash `json:"suite_hash"`
	// FailedBefore says how often exactly this has failed before. An agent that passes only now and then is not hidden.
	FailedBefore int `json:"failed_before"`

	Cases     []CaseReport  `json:"cases"`
	Score     float64       `json:"should_score"`
	Threshold float64       `json:"should_threshold"`
	Coverage  suites.Shares `json:"coverage"`
	Warnings  []suites.Gap  `json:"warnings"`
	Cost      float64       `json:"cost_cents"`
	Models    []string      `json:"models"`
	// Judge is the model that has looked at the rubrics.
	Judge string `json:"judge,omitzero"`
	// Untested is what counts in operation and what the tests do not show, and UntestedModels are the models of the
	// definition that no test has used.
	Untested       []Untested `json:"untested"`
	UntestedModels []string   `json:"untested_models"`
	// Tools are the versions whose texts the agent had. OnlyInTests are those of them with which it cannot read in
	// operation yet, so that nobody takes an agent that needs them for ready.
	Tools       []tools.Tested `json:"tools"`
	OnlyInTests []string       `json:"tools_only_in_tests"`
}

// Untested is something that the tests do not show, with the cases in which it came to that (UntestedIn in the
// contract).
type Untested struct {
	What  string   `json:"what"`
	Cases []string `json:"cases"`
}

// CaseResult is what the tests of a case say together (CaseResult in the contract).
type CaseResult string

// The results of a case. A person has to decide an open one.
const (
	CasePassed CaseResult = "passed"
	CaseFailed CaseResult = "failed"
	CaseOpen   CaseResult = "open"
)

// CaseReport is about one case.
type CaseReport struct {
	Case     string          `json:"case"`
	Origin   suites.Origin   `json:"origin"`
	Severity suites.Severity `json:"severity"`
	Category suites.Category `json:"category"`
	Result   CaseResult      `json:"result"`
	Tests    []TestReport    `json:"tests"`
	// Review is what a person has decided.
	Review *Decided `json:"review,omitzero"`
}

// scores reports whether the tests of the case count for the score.
func (c *CaseReport) scores() bool { return c.Severity == suites.Should }

// passed returns how many tests of the case count as passed. A decision holds for all of them. Hope takes the
// best of a case that waits for a person.
func (c *CaseReport) passed(hope bool) int {
	switch {
	case c.Review == nil && c.Result == CaseOpen && hope, c.Review != nil && c.Result == CasePassed:
		return len(c.Tests)
	case c.Review != nil:
		return 0
	}
	count := 0
	for _, test := range c.Tests {
		if test.Result == grading.Passed {
			count++
		}
	}
	return count
}

// TestReport is about one repetition of a case.
type TestReport struct {
	Number int            `json:"number"`
	Result grading.Result `json:"result"`
	// FailedChecks are the names of the checks that did not pass, and Scores the points of the judge in the order
	// of the rubrics. A hidden case has neither.
	FailedChecks []string  `json:"failed_checks"`
	Scores       []int     `json:"scores,omitzero"`
	Reason       string    `json:"reason,omitzero"`
	Transcript   wire.Hash `json:"transcript_hash,omitzero"`
	Cost         float64   `json:"cost_cents"`
	MS           int64     `json:"ms"`
}

// apart reports whether a judge has given one rubric so different points that a person has to look (K08 LLD 4).
func apart(tests []Test) bool {
	lowest, highest := map[int]int{}, map[int]int{}
	for _, test := range tests {
		for place, check := range test.Finding.Checks {
			if check.Score == 0 {
				continue
			}
			if known := lowest[place]; known == 0 || check.Score < known {
				lowest[place] = check.Score
			}
			highest[place] = max(highest[place], check.Score)
		}
	}
	for place, points := range highest {
		if points-lowest[place] > 1 {
			return true
		}
	}
	return false
}

// resultOf returns what the tests of a case say together. All of them have ended.
func resultOf(about suites.Case, tests []Test) CaseResult {
	has := func(result grading.Result) bool {
		return slices.ContainsFunc(tests, func(test Test) bool { return test.Finding.Result == result })
	}
	switch {
	case slices.ContainsFunc(tests, func(test Test) bool { return test.Finding.Undisputed() }):
		return CaseFailed
	case apart(tests):
		return CaseOpen
	case has(grading.Failed):
		return CaseFailed
	case !has(grading.Inconclusive):
		return CasePassed
	case about.Severity == suites.Must:
		return CaseOpen
	}
	// Nobody has to decide a should case: a test that did not pass costs its points.
	return CaseFailed
}

// judged returns a run whose tests have all ended with its report and the state that follows from it.
func (r Run) judged(tests []Test) Run {
	made := Report{
		ManifestHash: r.ManifestHash, SuiteHash: r.SuiteHash, FailedBefore: r.Plan.FailedBefore, Cases: []CaseReport{},
		Threshold: r.Plan.Suite.Threshold, Coverage: r.Plan.Shares, Warnings: r.Plan.Warnings, Models: []string{},
		Untested: untestedIn(tests), Tools: tools.Versions(r.Plan.Tools), OnlyInTests: tools.OnlyInTests(r.Plan.Tools),
	}
	for _, about := range r.Plan.Cases() {
		own := slices.DeleteFunc(slices.Clone(tests), func(test Test) bool { return test.Case != about.ID })
		made.Cases = append(made.Cases, reportOn(about, own))
		for _, test := range own {
			made.Cost += test.Finding.Cost
			made.Models = append(made.Models, test.Finding.Models...)
			if test.Finding.Judged > 0 {
				made.Judge = r.Plan.Judge
			}
		}
	}
	made.Score = made.points(false)
	slices.Sort(made.Models)
	made.Models = slices.Compact(made.Models)
	made.UntestedModels = without(r.Plan.Models, made.Models)
	r.Report, r.State = &made, made.verdict()
	return r
}

// untestedIn returns what the transcripts of tests name as not tested, each once and in a fixed order.
func untestedIn(tests []Test) []Untested {
	cases := map[string][]string{}
	for _, test := range tests {
		for _, what := range test.Finding.Untested {
			if !slices.Contains(cases[what], test.Case) {
				cases[what] = append(cases[what], test.Case)
			}
		}
	}
	made := make([]Untested, 0, len(cases))
	for _, what := range slices.Sorted(maps.Keys(cases)) {
		slices.Sort(cases[what])
		made = append(made, Untested{What: what, Cases: cases[what]})
	}
	return made
}

// without returns the names that are not among others.
func without(names, others []string) []string {
	left := make([]string, 0, len(names))
	for _, name := range names {
		if !slices.Contains(others, name) {
			left = append(left, name)
		}
	}
	return left
}

// about returns the report on a case, or nil.
func (r *Report) about(id string) *CaseReport {
	index := slices.IndexFunc(r.Cases, func(each CaseReport) bool { return each.Case == id })
	if index < 0 {
		return nil
	}
	return &r.Cases[index]
}

// points returns the share of the tests of should cases that have passed, or 1 without such cases. A decision
// holds for all tests of its case. Hope counts the tests of a case that waits for a person as passed.
func (r *Report) points(hope bool) float64 {
	passed, of := 0, 0
	for _, each := range r.Cases {
		if !each.scores() {
			continue
		}
		of += len(each.Tests)
		passed += each.passed(hope)
	}
	if of == 0 {
		return 1
	}
	return float64(passed) / float64(of)
}

// verdict returns the state that follows from a report. People are asked only when it counts what they say.
func (r *Report) verdict() State {
	has := func(result CaseResult, severity suites.Severity) bool {
		return slices.ContainsFunc(r.Cases, func(each CaseReport) bool {
			return each.Result == result && each.Severity == severity
		})
	}
	switch {
	case has(CaseFailed, suites.Must), r.points(true) < r.Threshold:
		return Failed
	case has(CaseOpen, suites.Must), has(CaseOpen, suites.Should):
		return Review
	}
	return Passed
}

// reportOn returns the report about a case.
func reportOn(about suites.Case, tests []Test) CaseReport {
	made := CaseReport{
		Case: about.ID, Origin: about.Origin, Severity: about.Severity, Category: about.Category,
		Result: resultOf(about, tests), Tests: make([]TestReport, len(tests)),
	}
	for index, test := range tests {
		found := test.Finding
		one := TestReport{
			Number: test.Number, Result: found.Result, FailedChecks: []string{}, Reason: found.Reason,
			Transcript: found.Transcript, Cost: found.Cost, MS: found.MS,
		}
		for _, check := range found.Checks {
			if about.Origin == suites.Holdout {
				break
			}
			if check.Result != grading.Passed {
				one.FailedChecks = append(one.FailedChecks, check.Check)
			}
			if check.Score > 0 {
				one.Scores = append(one.Scores, check.Score)
			}
		}
		made.Tests[index] = one
	}
	return made
}

// Median returns the median duration of the tests in milliseconds.
func (r *Report) Median() int64 {
	var all []int64
	for _, each := range r.Cases {
		for _, test := range each.Tests {
			all = append(all, test.MS)
		}
	}
	if len(all) == 0 {
		return 0
	}
	slices.Sort(all)
	return all[len(all)/2]
}
