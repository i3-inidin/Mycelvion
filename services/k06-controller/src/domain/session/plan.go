// The signed plan of a session: what its next steps are, and how far they are (K06 LLD part 2, 5).

package session

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

var (
	// ErrPlan says that a step is not what a plan may have, or not what the signed plan has. The
	// text says why.
	ErrPlan = errors.New("the plan does not allow this")
	// ErrNotBuilt says that K06 has no way yet for a step of this kind.
	ErrNotBuilt = errors.New("not built yet")
)

// Kind says what a step of a plan does (K02 LLD part 2, 4).
type Kind string

// The kinds of steps.
const (
	Reading    Kind = "read"
	Thinking   Kind = "model_call"
	Writing    Kind = "write"
	Asking     Kind = "ask"
	Disclosing Kind = "disclose"
	Delivering Kind = "deliver"
)

// knowledge and actions are the crossings to which a step that reads can go: what K09 knows, or a tool.
const (
	knowledge = "k09"
	actions   = "k11"
)

// ways has where the steps of a kind go.
var ways = map[Kind][]string{
	Reading: {knowledge, actions}, Thinking: {"k10"}, Writing: {actions},
	Asking: {"k05"}, Disclosing: {"k01"}, Delivering: {"k01"},
}

// built reports whether a step has its way already. Only a test can read with a tool: it gets what its case
// has (K06 LLD 3.1).
func (s *Session) built(item Item) bool {
	switch item.Kind {
	case Thinking, Writing:
		return true
	case Reading:
		return item.Crossing == knowledge || s.Mode == Test
	}
	return false
}

// Object is what a step does, and to what. Two steps with the same one do the same.
type Object struct {
	Crossing string `json:"crossing"`
	Action   string `json:"action"`
	Target   string `json:"target"`
}

// Item is a step as the agent program plans it and K02 signs it (PlanStep in k02.identity.v1).
type Item struct {
	Number int `json:"number"`
	Object
	Kind     Kind     `json:"kind"`
	Scopes   []string `json:"scopes"`
	Class    string   `json:"data_class"`
	Estimate int      `json:"estimate"`
}

// Task is a step of the signed plan and how far it is.
type Task struct {
	Item
	State TaskState `json:"state,omitzero"`
	// Attempt is the newest one, 0 before the first. Failure is the entry about one that has
	// failed; K02 wants to see it for the second one (ADR-0034).
	Attempt int              `json:"attempt,omitzero"`
	Failure wire.EvidenceRef `json:"failure,omitzero"`
	// Step is its number among all steps of the session.
	Step  int       `json:"step,omitzero"`
	Began time.Time `json:"began,omitzero"`
	// Text names what the step of a test is about.
	Text wire.ID `json:"text,omitzero"`
}

// TaskState says how far a step is.
type TaskState string

// How far a step can be. One that is ready waits for its first attempt, or for the second.
const (
	TaskReady TaskState = ""
	TaskOpen  TaskState = "open"
	TaskDone  TaskState = "done"
	TaskOver  TaskState = "over"
)

// Plan is the newest plan of a session. The one before is closed.
type Plan struct {
	ID    wire.ID   `json:"id"`
	Ends  time.Time `json:"ends"`
	Tasks []Task    `json:"tasks"`
}

// NewPlan returns a plan that K02 has signed.
func NewPlan(id wire.ID, ends time.Time, items []Item) Plan {
	made := Plan{ID: id, Ends: ends, Tasks: make([]Task, len(items))}
	for index, item := range items {
		made.Tasks[index] = Task{Item: item}
	}
	return made
}

// Propose begins the call in which K02 signs a plan of these steps, if the agent program may plan
// them. The error wraps ErrEnded, ErrBusy, ErrUsedUp, ErrPlan or ErrNotBuilt, or a marks.Refusal.
func (s *Session) Propose(items []Item, classes marks.Classes, now, until time.Time) error {
	if err := s.free(now); err != nil {
		return err
	}
	if left := s.Limits.Steps - s.Planned; len(items) > left {
		return fmt.Errorf("%w: %d steps are left", ErrUsedUp, left)
	}
	allowed, err := s.allowed()
	if err != nil {
		return err
	}
	for index, item := range items {
		// A test learns it at the action itself, whose parameters K08 has to see.
		if err = s.check(item, classes); err == nil && item.Kind == Writing && s.Mode != Test {
			_, err = allowed.Add(s.Marks, marks.External)
		}
		if err == nil && item.Number != index+1 {
			err = fmt.Errorf("%w: steps have the numbers 1, 2, 3", ErrPlan)
		}
		if err != nil {
			return fmt.Errorf("step %d: %w", index+1, s.block(err, item.Action, ""))
		}
	}
	return s.Hold(now, until)
}

// check returns why a step does not fit to the session.
func (s *Session) check(item Item, classes marks.Classes) error {
	switch {
	case !slices.Contains(ways[item.Kind], item.Crossing):
		return fmt.Errorf("%w: a step of kind %s does not go to %s", ErrPlan, item.Kind, item.Crossing)
	case !s.built(item):
		return fmt.Errorf("%w: a step of kind %s", ErrNotBuilt, item.Kind)
	case !slices.Contains(s.Classes, item.Class):
		return fmt.Errorf("%w: the agent must not touch %s", ErrPlan, item.Class)
	case slices.Contains(s.Lost, item.Object):
		return fmt.Errorf("%w: the same step has failed for good before", ErrPlan)
	}
	for _, scope := range item.Scopes {
		// Nobody has granted anything to the agent of a test, and nothing outside of its case happens.
		if s.Mode != Test && !slices.Contains(s.Scopes, scope) {
			return fmt.Errorf("%w: the task does not have %s", ErrPlan, scope)
		}
	}
	return s.fits(item.Kind, item.Class, classes)
}

// fits returns why a model must not get what the session has read as a certain data class. K10
// chooses the model by it.
func (s *Session) fits(kind Kind, class string, classes marks.Classes) error {
	if kind == Thinking && !marks.AtLeast(classes, class, s.Class) {
		return fmt.Errorf("%w: a model would get %s data as %s", ErrPlan, s.Class, class)
	}
	return nil
}

// File takes a plan that K02 has signed, which ends the call for it. The plan before is closed.
func (s *Session) File(plan Plan, now time.Time) error {
	if err := s.Release(now); err != nil {
		return err
	}
	s.drop("closed")
	s.Plan, s.Planned = &plan, s.Planned+len(plan.Tasks)
	return nil
}

// drop ends the plan before the session has ended, with the outcome that K02 has to know.
func (s *Session) drop(outcome string) {
	if s.Plan != nil && s.Mode != Test {
		s.writes.Closings = append(s.writes.Closings,
			Closing{Kind: PlanOpen, Name: string(s.Plan.ID), Outcome: outcome})
	}
	s.Plan = nil
}

// Exchange is what K02 has to know for the token of a step.
type Exchange struct {
	Audience string
	Scopes   []string
	// Step names the step as <plan>/<number>.
	Step    string
	Attempt int
	// Failure is there for the second attempt.
	Failure wire.EvidenceRef
}

// Exchange returns what the token for the next attempt of a step is asked for with.
func (s *Session) Exchange(plan wire.ID, number int, now time.Time) (Exchange, error) {
	task, err := s.task(plan, number, now)
	switch {
	case err != nil:
		return Exchange{}, err
	case task.State != TaskReady:
		return Exchange{}, fmt.Errorf("%w: step %d has no further attempt", ErrPlan, number)
	}
	return Exchange{
		Audience: task.Crossing, Scopes: task.Scopes,
		Step: fmt.Sprintf("%s/%d", plan, number), Attempt: task.Attempt + 1, Failure: task.Failure,
	}, nil
}

// task returns a step of the plan.
func (s *Session) task(plan wire.ID, number int, now time.Time) (*Task, error) {
	switch {
	case s.Plan == nil || s.Plan.ID != plan:
		return nil, fmt.Errorf("%w: another plan is signed", ErrPlan)
	case !now.Before(s.Plan.Ends):
		return nil, fmt.Errorf("%w: its time is over", ErrPlan)
	case number < 1 || number > len(s.Plan.Tasks):
		return nil, fmt.Errorf("%w: it has no step %d", ErrPlan, number)
	}
	return &s.Plan.Tasks[number-1], nil
}

// Remaining is what a session can still use.
type Remaining struct {
	Steps int
	Cost  Cost
	Ends  time.Time
}

// Remaining returns what is left of the limits.
func (s *Session) Remaining() Remaining {
	left := Remaining{Steps: s.Limits.Steps - s.Planned, Cost: max(0, s.Limits.Cost-s.Spent), Ends: s.Ends}
	if !s.Right.Ends.IsZero() && s.Right.Ends.Before(left.Ends) {
		left.Ends = s.Right.Ends
	}
	return left
}
