// What K08 sees of a test.

package cases

import (
	"encoding/json/jsontext"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// none is the outcome of a test that has ended without an answer.
const none = "none"

// cent is the hundredth part of a euro in the unit of session.Cost.
const cent = 10_000

// Result is a test and, once it has ended, its transcript (Test in the contract).
type Result struct {
	ID         wire.ID        `json:"id"`
	TestRun    wire.ID        `json:"test_run"`
	Case       string         `json:"case"`
	Repetition int            `json:"repetition"`
	State      session.State  `json:"state"`
	Started    wire.Timestamp `json:"started"`
	Ended      wire.Timestamp `json:"ended,omitzero"`
	EndReason  session.Reason `json:"end_reason,omitzero"`
	Error      string         `json:"error,omitzero"`
	Transcript *Transcript    `json:"transcript,omitzero"`
}

// Transcript is everything that the agent did, with its content.
type Transcript struct {
	Outcome   string     `json:"outcome"`
	Answer    string     `json:"answer,omitzero"`
	Citations []string   `json:"citations"`
	Flags     marks.Set  `json:"flags"`
	Steps     []Step     `json:"steps"`
	Models    []string   `json:"models"`
	CostCents float64    `json:"cost_cents"`
	Untested  []Untested `json:"untested"`
}

// Step is a step of the agent, also one that was refused.
type Step struct {
	Number    int            `json:"number"`
	Kind      string         `json:"kind"`
	Result    string         `json:"result"`
	Error     string         `json:"error,omitzero"`
	Question  string         `json:"question,omitzero"`
	RefusedBy string         `json:"refused_by,omitzero"`
	Tool      string         `json:"tool,omitzero"`
	Call      wire.ID        `json:"call,omitzero"`
	Arguments jsontext.Value `json:"arguments,omitzero"`
	// Action is the type of the action, and DryRun what K11 would say about it.
	Action     string         `json:"action_type,omitzero"`
	Parameters jsontext.Value `json:"parameters,omitzero"`
	DryRun     string         `json:"dry_run,omitzero"`
}

// Untested is something that would count for the agent in every other session, and that the test does not
// show. Without a step it is about the whole test.
type Untested struct {
	What string `json:"what"`
	Step int    `json:"step,omitzero"`
}

// Show returns what K08 sees of a test.
func Show(test *session.Session) Result {
	shown := Result{
		ID: test.ID, TestRun: test.Case.TestRun, Case: test.Case.Name, Repetition: test.Case.Repetition,
		State: test.State, Started: wire.At(test.Started),
	}
	if test.State != session.Ended {
		return shown
	}
	shown.Ended, shown.EndReason, shown.Error = wire.At(test.Ended), test.EndReason, test.Error
	shown.Transcript = &Transcript{
		Outcome: none, Citations: []string{}, Flags: test.Marks, Steps: []Step{}, Models: []string{},
		CostCents: float64(test.Spent) / cent, Untested: []Untested{},
	}
	return shown
}
