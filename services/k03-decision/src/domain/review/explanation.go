// Why a decision was made: the outcome of every step, derived from what the entry says.

package review

import "github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"

// Outcome is how a step ended.
type Outcome string

// The outcomes. A step is skipped when it does not look at such a question, or when an earlier one has
// denied it.
const (
	Passed  Outcome = "passed"
	Failed  Outcome = "failed"
	Skipped Outcome = "skipped"
)

// Explanation is a decision with the way to it.
type Explanation struct {
	Past
	// Outcomes has one outcome for each of decision.Steps.
	Outcomes []Outcome
	// Permits and Forbids are the rules that let the decision end as it did.
	Permits, Forbids []string
}

// explain derives the outcomes: the entry names the step that denied the question, and which steps look
// at a question follows from the question.
func explain(past Past) *Explanation {
	explained := &Explanation{Past: past}
	for _, step := range decision.Steps {
		explained.Outcomes = append(explained.Outcomes, past.outcome(step))
	}
	switch {
	case past.Allowed:
		explained.Permits = past.Rules
	case past.Reason == decision.RuleForbids:
		explained.Forbids = past.Rules
	}
	return explained
}

// outcome returns how one step ended. A denial is recorded as well, so there was evidence every time.
func (p *Past) outcome(step decision.Step) Outcome {
	isDelegated := p.Actor != "" || p.Principal.IsServiceAccount()
	switch {
	case step == decision.StepEvidence:
		return Passed
	case !step.Applies(p.Action, isDelegated), !p.Allowed && step > p.Step:
		return Skipped
	case !p.Allowed && step == p.Step:
		return Failed
	}
	return Passed
}
