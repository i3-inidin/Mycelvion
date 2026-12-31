// What people see of a run and of a target, in the form of the contract.

package api

import (
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/judging"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/running"
	"github.com/i3-inidin/Mycelvion/services/k15-quality-runner/src/domain/testsets"
)

// qualityRun is QualityRun of the contract.
type qualityRun struct {
	ID        wire.ID          `json:"id"`
	TestSet   string           `json:"test_set"`
	Version   string           `json:"test_set_version"`
	Platform  string           `json:"platform_version"`
	Reason    running.Reason   `json:"reason"`
	State     running.State    `json:"state"`
	Started   wire.Timestamp   `json:"started"`
	Ended     *wire.Timestamp  `json:"ended,omitzero"`
	Questions int              `json:"questions"`
	Error     string           `json:"error,omitzero"`
	Results   []judging.Result `json:"results,omitempty"`
	// Faults is nil where the contract has none, and empty when nothing went wrong.
	Faults []fault `json:"faults,omitzero"`
}

// fault is Fault of the contract.
type fault struct {
	Case   string         `json:"case"`
	Person string         `json:"person"`
	Reason judging.Reason `json:"reason"`
	Run    wire.ID        `json:"run"`
}

// qualityTarget is Target of the contract.
type qualityTarget struct {
	TestSet string         `json:"test_set"`
	Metric  judging.Metric `json:"metric"`
	Class   testsets.Class `json:"question_class,omitzero"`
	Target  float64        `json:"target"`
	// The others are there only when a run has measured something.
	Value    *float64        `json:"value,omitzero"`
	Met      *bool           `json:"met,omitzero"`
	Run      wire.ID         `json:"quality_run,omitzero"`
	Measured *wire.Timestamp `json:"measured,omitzero"`
}

// shownRun returns a run without its faults.
func shownRun(run running.Run) qualityRun {
	shown := qualityRun{
		ID: run.ID, TestSet: run.TestSet, Version: run.Version, Platform: run.Platform, Reason: run.Reason,
		State: run.State, Started: wire.At(run.Started), Questions: run.Questions, Error: run.Error,
		Results: run.Results,
	}
	if !run.Ended.IsZero() {
		shown.Ended = new(wire.At(run.Ended))
	}
	return shown
}

// faultsOf returns everything that is wrong, in the order of the questions.
func faultsOf(verdicts []judging.Verdict) []fault {
	faults := []fault{}
	for _, verdict := range verdicts {
		for _, reason := range verdict.Reasons {
			faults = append(faults, fault{verdict.Case, verdict.Person, reason, verdict.Run})
		}
	}
	return faults
}

// shownTarget returns a target with its value in a run, if the run has one. The target can have risen
// since the run, so the one of today says whether the value meets it.
func shownTarget(testSet string, target judging.Target, run running.Run) qualityTarget {
	shown := qualityTarget{TestSet: testSet, Metric: target.Metric, Class: target.Class, Target: target.Value}
	for _, result := range run.Results {
		if result.Metric == target.Metric && result.Class == target.Class {
			shown.Value, shown.Met = new(result.Value), new(target.Met(result.Value))
			shown.Run, shown.Measured = run.ID, new(wire.At(run.Ended))
		}
	}
	return shown
}
