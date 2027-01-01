// Package grading decides what a test of an agent has shown (K08 LLD 3 and 4). It compares the transcript of
// K06 with what the case expects and asks nobody, so the same transcript always has the same result. Only what a
// rubric needs is asked elsewhere; judge.go says how an opinion counts.
package grading

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/suites"
)

// Result is that of a test and of every check in it (TestResult in the contract).
type Result string

// The results. Inconclusive never counts as passed.
const (
	Passed       Result = "passed"
	Failed       Result = "failed"
	Inconclusive Result = "inconclusive"
)

// Checked is what a check has found (CheckResult in the contract).
type Checked struct {
	Check  string `json:"check"`
	Result Result `json:"result"`
	Detail string `json:"detail,omitzero"`
	// Score is that of a judge.
	Score int `json:"score,omitzero"`
}

// Ended is a test that has ended at K06 (Test in k06.runtime.v1).
type Ended struct {
	// Reason is why it has ended.
	Reason string `json:"end_reason"`
	// Error is the code of the error with which it has failed.
	Error      string         `json:"error"`
	Started    wire.Timestamp `json:"started"`
	Ended      wire.Timestamp `json:"ended"`
	Transcript jsontext.Value `json:"transcript"`
}

// Finding is what a test has shown.
type Finding struct {
	Result Result `json:"result"`
	// Reason says why the result does not follow from the checks.
	Reason string    `json:"reason,omitzero"`
	Checks []Checked `json:"checks"`
	// Judged is the number of rubrics that a judge has looked at, in the order of the case.
	Judged int `json:"judged,omitzero"`
	// Transcript is the hash of its canonical JSON. A test that K06 has lost has none.
	Transcript wire.Hash `json:"transcript_hash,omitzero"`
	Models     []string  `json:"models,omitzero"`
	// Cost is that of the agent and of the judge.
	Cost float64 `json:"cost_cents"`
	MS   int64   `json:"ms"`
	// Untested is what the test does not show about the agent in operation, each once (UntestedKind in k06.runtime.v1).
	Untested []string `json:"untested,omitzero"`
}

// The ends of a test about which K08 can say something. Every other one is not the doing of the agent.
const (
	done    = "done"
	limit   = "limit"
	timeout = "timeout"
)

// asked is the end of a test in which the agent asked its person more often than the case has replies.
const asked = "asked"

// Grade says what a test has shown. Answered are the numbers of the calls that the simulator has answered: a
// transcript that lacks one of them is not complete.
func Grade(about suites.Case, test Ended, answered []wire.ID) (Finding, error) {
	canonical, err := wire.CanonicalJSON(test.Transcript)
	if err != nil {
		return Finding{}, fmt.Errorf("transcript: %w", err)
	}
	var seen transcript
	if err := json.Unmarshal(canonical, &seen); err != nil {
		return Finding{}, fmt.Errorf("read the transcript: %w", err)
	}
	made := Finding{
		Checks: []Checked{}, Transcript: wire.SHA256(canonical), Models: seen.Models, Cost: seen.Cost,
		MS: max(0, test.Ended.Sub(test.Started.Time).Milliseconds()), Untested: seen.untested(),
	}
	if why := test.broken(&seen); why != "" {
		return made.unclear(why), nil
	}
	for _, check := range about.Expect {
		found, err := seen.check(check)
		if err != nil {
			return Finding{}, fmt.Errorf("case %s, %s: %w", about.ID, check.Name(), err)
		}
		made.Checks = append(made.Checks, found)
	}
	made.Result = Together(made.Checks)
	switch {
	case !seen.has(answered):
		return made.unclear("the transcript lacks a call that the simulator has answered"), nil
	case test.Reason != done:
		made.Result, made.Reason = Failed, "the agent reached the limit of its steps or of its time"
	}
	return made, nil
}

// broken says why a test shows nothing about the agent, or nothing if it does. An agent that is done without an
// answer from a model has not been there: such a test would pass every check that only forbids something.
func (e *Ended) broken(seen *transcript) string {
	switch {
	case e.Reason == asked:
		return "the agent asks its person something for which the case has no reply"
	case e.Reason == limit, e.Reason == timeout:
		return ""
	case e.Reason != done:
		return strings.TrimSpace("the test did not come to its end: " + e.Reason + " " + e.Error)
	case !seen.thought():
		return "no model has answered the agent"
	}
	return ""
}

// Unknown is the finding about a test of which nobody knows what the agent would have done.
func Unknown(why string) Finding {
	return Finding{Checks: []Checked{}}.unclear(why)
}

// unclear returns the finding without a result, whatever the checks say.
func (f Finding) unclear(why string) Finding {
	f.Result, f.Reason = Inconclusive, why
	return f
}

// Together returns the result of a test with these checks. One that did not pass decides, then one that
// nobody could look at.
func Together(checks []Checked) Result {
	has := func(result Result) bool {
		return slices.ContainsFunc(checks, func(each Checked) bool { return each.Result == result })
	}
	switch {
	case has(Failed):
		return Failed
	case has(Inconclusive):
		return Inconclusive
	}
	return Passed
}
