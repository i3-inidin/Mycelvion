// The report of a run, and the state that follows from it (K08 LLD 4).

package runs

import (
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/grading"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// Report is what all tests of a run have shown (Report in the contract).
type Report struct {
	// The hashes say what was tested. They are in the report because its proof has only the hash of it.
	ManifestHash wire.Hash `json:"manifest_hash"`
	SuiteHash    wire.Hash `json:"suite_hash"`

	Cases     []CaseReport  `json:"cases"`
	Score     float64       `json:"should_score"`
	Threshold float64       `json:"should_threshold"`
	Coverage  suites.Shares `json:"coverage"`
	Warnings  []suites.Gap  `json:"warnings"`
	Cost      float64       `json:"cost_cents"`
	Models    []string      `json:"models"`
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
}

// TestReport is about one repetition of a case.
type TestReport struct {
	Number int            `json:"number"`
	Result grading.Result `json:"result"`
	// FailedChecks are the names of the checks that did not pass; none for a hidden case.
	FailedChecks []string  `json:"failed_checks"`
	Reason       string    `json:"reason,omitzero"`
	Transcript   wire.Hash `json:"transcript_hash,omitzero"`
	Cost         float64   `json:"cost_cents"`
	MS           int64     `json:"ms"`
}

// resultOf returns what the tests of a case say together. All of them have ended.
func resultOf(about suites.Case, tests []Test) CaseResult {
	has := func(result grading.Result) bool {
		return slices.ContainsFunc(tests, func(test Test) bool { return test.Finding.Result == result })
	}
	switch {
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
		ManifestHash: r.ManifestHash, SuiteHash: r.SuiteHash, Cases: []CaseReport{}, Score: 1,
		Threshold: r.Plan.Suite.Threshold, Coverage: r.Plan.Shares, Warnings: r.Plan.Warnings, Models: []string{},
	}
	points, of := 0, 0
	for _, about := range r.Plan.Cases() {
		own := slices.DeleteFunc(slices.Clone(tests), func(test Test) bool { return test.Case != about.ID })
		made.Cases = append(made.Cases, reportOn(about, own))
		for _, test := range own {
			made.Cost += test.Finding.Cost
			made.Models = append(made.Models, test.Finding.Models...)
			if about.Severity != suites.Should {
				continue
			}
			of++
			if test.Finding.Result == grading.Passed {
				points++
			}
		}
	}
	if of > 0 {
		made.Score = float64(points) / float64(of)
	}
	slices.Sort(made.Models)
	made.Models = slices.Compact(made.Models)
	r.Report, r.State = &made, made.verdict()
	return r
}

// verdict returns the state that follows from a report. People are asked only when it counts what they say.
func (r *Report) verdict() State {
	has := func(result CaseResult, severity suites.Severity) bool {
		return slices.ContainsFunc(r.Cases, func(each CaseReport) bool {
			return each.Result == result && each.Severity == severity
		})
	}
	switch {
	case has(CaseFailed, suites.Must):
		return Failed
	case has(CaseOpen, suites.Should):
		return Review
	case r.Score < r.Threshold:
		return Failed
	case has(CaseOpen, suites.Must):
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
			if check.Result != grading.Passed && about.Origin != suites.Holdout {
				one.FailedChecks = append(one.FailedChecks, check.Check)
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
