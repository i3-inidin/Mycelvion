// Package task has the rules for tasks of people: who may complete one, and with what (K07 LLD 3 and 3.1). It
// keeps nothing and asks nobody; whoever calls it knows the run, and has asked K03 whether the person may
// complete the task at all.
package task

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// State is what has become of a task.
type State string

// The states.
const (
	Open      State = "open"
	Done      State = "done"
	TimedOut  State = "timed_out"
	Cancelled State = "cancelled"
)

// Task is a task of a run.
type Task struct {
	Run        wire.ID
	Definition *definition.Definition
	Step       *definition.Step
	State      State
	// Due is when the time for it is over; zero is as long as the run.
	Due time.Time
	// Person is whom the run belongs to, and Deciders are those who have decided in it before.
	Person   wire.Pseudonym
	Deciders []wire.Pseudonym
	// Binding is the hash of what a decision binds. A task that binds nothing has none.
	Binding wire.Hash
}

// Result is what a person says about a task (TaskResult in the contract).
type Result struct {
	Outcome string         `json:"outcome"`
	Reason  string         `json:"reason"`
	Binding wire.Hash      `json:"binding"`
	Values  jsontext.Value `json:"values"`
}

// What K07 itself has done wrong. Nobody decides then: a decision about content that nobody has bound would be
// taken for a bound one, and a binding of a task that binds nothing says something that is not so.
var (
	errUnbound = errors.New("the task has to bind what is decided about, and has no binding")
	errBound   = errors.New("the task binds nothing, and has a binding")
)

// Admits reports whether four eyes let a person complete the task: nobody decides about a run of their own,
// or twice in the same run.
func (t *Task) Admits(person wire.Pseudonym) bool {
	decision := t.Step.Decision
	return decision == nil || !decision.FourEyes ||
		person != t.Person && !slices.Contains(t.Deciders, person)
}

// Complete checks what a person says about a task and returns what they have filled in, as expressions read
// it. An error means that the task stays as it is.
func (t *Task) Complete(by wire.Pseudonym, now time.Time, result Result) (map[string]any, error) {
	if !t.Admits(by) {
		return nil, refusal.New(refusal.FourEyes, "somebody else has to decide")
	}
	if err := t.waits(now); err != nil {
		return nil, err
	}
	if err := t.binds(result.Binding); err != nil {
		return nil, err
	}
	if !slices.Contains(t.Step.Outcomes, result.Outcome) {
		return nil, refusal.New(refusal.InvalidRequest,
			"outcome: the task has only "+strings.Join(t.Step.Outcomes, ", "))
	}
	decision := t.Step.Decision
	if decision != nil && decision.ReasonRequired && strings.TrimSpace(result.Reason) == "" {
		return nil, refusal.New(refusal.InvalidRequest, "reason: the task needs one")
	}
	return t.Definition.Filled(t.Step, result.Values)
}

// waits checks that the task still waits for somebody. When its time is over it has ended, also if nobody
// has noted that yet.
func (t *Task) waits(now time.Time) error {
	switch {
	case t.State == Done:
		return refusal.New(refusal.TaskDone, "somebody has completed the task")
	case t.State != Open:
		return refusal.New(refusal.TaskEnded, "the task is "+string(t.State))
	case !t.Due.IsZero() && !now.Before(t.Due):
		return refusal.New(refusal.TaskEnded, "the time for the task is over")
	}
	return nil
}

// binds checks that a person has decided about what the task is about.
func (t *Task) binds(seen wire.Hash) error {
	bound := t.Step.Decision != nil && len(t.Step.Decision.BindsTo) > 0
	switch {
	case bound && t.Binding == "":
		return errUnbound
	case !bound && t.Binding != "":
		return errBound
	case bound && seen == "":
		return refusal.New(refusal.InvalidRequest, "binding: the task has one, which the decision has to name")
	case !bound && seen != "":
		return refusal.New(refusal.InvalidRequest, "binding: the task has none")
	case seen != t.Binding:
		return refusal.New(refusal.BindingChanged, "the decision is about another content")
	}
	return nil
}
