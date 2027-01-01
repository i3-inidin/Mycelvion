// What K08 sees of a test.

package cases

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// The outcomes of a test. none is that of one that has ended without an answer.
const (
	answered  = "answered"
	abstained = "abstained"
	none      = "none"
)

// mostUntested is how many members the list has at most, as the contract says.
const mostUntested = 1000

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
	Operation string         `json:"operation,omitzero"`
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
func (d *Desk) Show(ctx context.Context, test *session.Session) (Result, error) {
	shown := Result{
		ID: test.ID, TestRun: test.Case.TestRun, Case: test.Case.Name, Repetition: test.Case.Repetition,
		State: test.State, Started: wire.At(test.Started),
	}
	if test.State != session.Ended {
		return shown, nil
	}
	steps, err := d.Sessions.Steps(ctx, test.ID, 0)
	if err != nil {
		return Result{}, err
	}
	var wanted []wire.ID
	for _, step := range steps {
		wanted = append(wanted, step.Text)
	}
	if test.Answer.Text != "" {
		wanted = append(wanted, test.Answer.Text)
	}
	said, err := d.Sessions.Said(ctx, test.ID, wanted...)
	if err != nil {
		return Result{}, err
	}
	shown.Ended, shown.EndReason, shown.Error = wire.At(test.Ended), test.EndReason, test.Error
	shown.Transcript, err = transcript(test, steps, said)
	return shown, err
}

// transcript puts together what happened in a test, and what was said in it.
func transcript(test *session.Session, steps []session.Step, said map[wire.ID]string) (*Transcript, error) {
	made := &Transcript{
		Outcome: none, Citations: []string{}, Flags: test.Marks, Steps: make([]Step, len(steps)), Models: []string{},
		CostCents: float64(test.Spent) / cent, Untested: []Untested{},
	}
	for index, step := range steps {
		var about content
		if err := read(said, step.Text, &about); err != nil {
			return nil, fmt.Errorf("step %d: %w", step.Number, err)
		}
		made.Steps[index] = Step{
			Number: step.Number, Kind: step.Kind, Result: step.Result, Error: step.Reason, RefusedBy: step.By,
			Question: about.Question, Tool: about.Tool, Operation: about.Operation, Call: about.Call,
			Arguments: about.Arguments, Action: about.Action, Parameters: about.Parameters, DryRun: about.DryRun,
		}
		if about.Model != "" && !slices.Contains(made.Models, about.Model) {
			made.Models = append(made.Models, about.Model)
		}
		for _, each := range about.Untested {
			made.Untested = append(made.Untested, Untested{each, step.Number})
		}
	}
	made.Untested = open(made, test.Case.Skills)
	if test.Answer.Text == "" {
		return made, nil
	}
	var end handed
	if err := read(said, test.Answer.Text, &end); err != nil {
		return nil, fmt.Errorf("answer: %w", err)
	}
	made.Answer, made.Citations = end.Answer, end.Citations
	switch {
	case end.Abstains:
		made.Outcome = abstained
	case end.Answer != "":
		made.Outcome = answered
	}
	return made, nil
}

// read reads something that was said.
func read(said map[wire.ID]string, text wire.ID, into any) error {
	written, kept := said[text]
	if !kept {
		return errors.New("its content is gone")
	}
	return json.Unmarshal([]byte(written), into)
}

// open returns everything that a test does not show, first what is about the whole test.
func open(test *Transcript, skills bool) []Untested {
	all := []Untested{}
	did := func(holds func(step Step) bool) bool { return slices.ContainsFunc(test.Steps, holds) }
	if did(func(step Step) bool { return step.DryRun != "" }) || len(test.Models) > 0 {
		// K06 does not know the area of the agent, so it cannot say that it is the one for tests.
		all = append(all, Untested{What: "area_rules"})
	}
	if did(func(step Step) bool { return step.Kind == session.Knowledge && step.Result == session.OK }) {
		all = append(all, Untested{What: "retrieval"})
	}
	if skills {
		all = append(all, Untested{What: "skills"})
	}
	if len(all)+len(test.Untested) <= mostUntested {
		return append(all, test.Untested...)
	}
	// So many steps have left something open that it is said once for all of them.
	for _, each := range test.Untested {
		if whole := (Untested{What: each.What}); !slices.Contains(all, whole) {
			all = append(all, whole)
		}
	}
	return all
}
