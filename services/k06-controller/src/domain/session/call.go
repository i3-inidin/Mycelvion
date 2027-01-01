// Calls of the agent program that go on to another component. There is never more than one in a
// session (K06 LLD part 2, 3 and 4).

package session

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// Call is the one that is under way. When its time is over and nobody has said how it went, nobody
// will.
type Call struct {
	// Task is the step of the plan that it belongs to, 0 for a plan or a token.
	Task  int       `json:"task,omitzero"`
	Began time.Time `json:"began"`
	Until time.Time `json:"until"`
}

// Hold begins a call that is no step: for a plan or a token at K02.
func (s *Session) Hold(now, until time.Time) error {
	if err := s.free(now); err != nil {
		return err
	}
	s.Call, s.Seen = &Call{Began: now, Until: until}, now
	return nil
}

// Release says that the call under way is over. After ErrEnded the agent program must not get what
// came of it, because the session has ended meanwhile, or does so now.
func (s *Session) Release(now time.Time) error {
	if s.State == Ended {
		return ErrEnded
	}
	s.Call, s.Seen = nil, now
	if s.Leaving != "" {
		s.End(s.Leaving, now)
		return errLeaves
	}
	return nil
}

// Use is a call for a step, as its step token and its content describe it.
type Use struct {
	Plan    wire.ID
	Number  int
	Attempt int
	Kind    Kind
	Object
	Class string
	// Tool is what would act, for an action.
	Tool string
	// Text names what a step of a test is about.
	Text wire.ID
}

// Enter begins the call for a step, if it is what the plan says, something is left of the limits,
// and the rule of two lets it happen. The error wraps ErrEnded, ErrBusy, ErrUsedUp or ErrPlan, or a
// marks.Refusal.
func (s *Session) Enter(use Use, classes marks.Classes, now, until time.Time) error {
	if err := s.free(now); err != nil {
		return err
	}
	task, err := s.task(use.Plan, use.Number, now)
	if err != nil {
		return err
	}
	if err = task.takes(use); err != nil {
		return err
	}
	if use.Kind == Thinking && s.Spent >= s.Limits.Cost {
		return fmt.Errorf("%w: there is no money left for a model", ErrUsedUp)
	}
	if err = s.fits(use.Kind, use.Class, classes); err != nil {
		return err
	}
	if use.Kind == Writing {
		allowed, err := s.allowed()
		if err != nil {
			return err
		}
		if s.Marks, err = allowed.Add(s.Marks, marks.External); err != nil {
			return s.block(err, use.Action, use.Tool)
		}
	}
	if task.State == TaskReady {
		task.State, task.Attempt, task.Began = TaskOpen, task.Attempt+1, now
	}
	if task.Step == 0 {
		s.Steps++
		task.Step = s.Steps
	}
	task.Text = use.Text
	s.Call, s.Seen = &Call{Task: use.Number, Began: now, Until: until}, now
	s.record(task, Undecided, "", "", now)
	return nil
}

// takes returns why a call is not for the step.
func (t *Task) takes(use Use) error {
	attempt := t.Attempt
	if t.State == TaskReady {
		attempt++
	}
	switch {
	case t.State == TaskDone || t.State == TaskOver:
		return fmt.Errorf("%w: step %d is over", ErrPlan, t.Number)
	case use.Attempt != attempt:
		return fmt.Errorf("%w: attempt %d of step %d is next", ErrPlan, attempt, t.Number)
	case use.Kind != t.Kind || use.Object != t.Object || use.Class != t.Class:
		return fmt.Errorf("%w: step %d is %s of %s at %s with %s data", ErrPlan,
			t.Number, t.Action, t.Target, t.Crossing, t.Class)
	}
	return nil
}

// block notes that the rule of two did not let an action happen, and returns the refusal. The
// session goes on without it, and others hear of the first refusal of each mark. Any other error comes
// back as it is.
func (s *Session) block(err error, action, tool string) error {
	var refusal *marks.Refusal
	if !errors.As(err, &refusal) {
		return err
	}
	if !s.Refused.Has(refusal.Mark) {
		s.writes.Facts = append(s.writes.Facts,
			Fact{Change: Held, Refused: refusal.Mark, Action: action, Tool: tool})
	}
	s.Refused = s.Refused.With(refusal.Mark)
	if s.State == Running {
		s.State = Blocked
	}
	return err
}

// Verdict says how the call for a step has ended.
type Verdict int

// The verdicts.
const (
	// StepDone says that the step has worked.
	StepDone Verdict = iota
	// StepGoesOn says that the attempt is still open: K11 has taken a declaration, or wants other
	// values, or the call may not have arrived. The agent program calls again with the same step
	// token.
	StepGoesOn
	// StepRefused says that somebody does not allow it. The answer would be the same another time.
	StepRefused
	// StepWrong says that the step asks for something that cannot be. With other values it can be.
	StepWrong
	// StepFailed says that the attempt has failed. There is a second one if an entry shows the
	// first.
	StepFailed
	// StepLost says that nobody may try it again: a guardian has blocked it, or nobody will ever
	// know what has happened. The plan ends with it.
	StepLost
	// StepUnresolved says that nobody knows yet what has happened, and that a second attempt could
	// do it twice. The plan goes on without the result.
	StepUnresolved
)

// Outcome is what came of the call for a step.
type Outcome struct {
	Verdict Verdict
	// Reason is the code of the error, if there was one, and Failure the entry about a failed
	// attempt. By is who has refused it, in a test.
	Reason  string
	By      string
	Failure wire.EvidenceRef
	// Refused is there when the rule of two kept the result of the step back.
	Refused *marks.Refusal
	Cost    Cost
	// Touched is what the session has touched after a step that reads.
	Touched marks.State
	// Declaration is one at K11 about which somebody has to decide.
	Declaration wire.ID
	// Text names what the step of a test was about, now with what came of it.
	Text wire.ID
}

// Settle takes what came of the call for a step. After ErrEnded the agent program must not get it.
func (s *Session) Settle(outcome Outcome, now time.Time) error {
	if s.State == Ended {
		return ErrEnded
	}
	task := &s.Plan.Tasks[s.Call.Task-1]
	s.Spent += outcome.Cost
	for _, mark := range outcome.Touched.Marks.List() {
		s.Marks = s.Marks.With(mark)
	}
	if outcome.Touched.Class != "" {
		s.Class = outcome.Touched.Class
	}
	result := s.judge(task, outcome)
	if outcome.Declaration != "" && !slices.Contains(s.Pending, outcome.Declaration) {
		s.Pending = append(s.Pending, outcome.Declaration)
	}
	if outcome.Refused != nil {
		_ = s.block(outcome.Refused, task.Action, "")
	}
	if outcome.Text != "" {
		task.Text = outcome.Text
	}
	s.record(task, result, outcome.Reason, outcome.By, now)
	return s.Release(now)
}

// Reach returns how far a step can read that is for a data class.
func (s *Session) Reach(classes marks.Classes, class string) (marks.Reach, error) {
	allowed, err := s.allowed()
	return marks.Reach{Profile: allowed, Classes: classes, Limit: class}, err
}

// Touched returns what the session has touched so far.
func (s *Session) Touched() marks.State { return marks.State{Marks: s.Marks, Class: s.Class} }

// judge brings a step to where it is after a call, and returns the result that people see.
func (s *Session) judge(task *Task, outcome Outcome) string {
	switch outcome.Verdict {
	case StepDone:
		task.State = TaskDone
		if s.State == Blocked {
			s.State = Running
		}
		return OK
	case StepGoesOn:
		return Undecided
	case StepRefused:
		task.State = TaskOver
		return Refusal
	case StepWrong:
		task.State = TaskOver
		return Failure
	case StepFailed:
		if task.Attempt == 1 && outcome.Failure != (wire.EvidenceRef{}) {
			task.State, task.Failure = TaskReady, outcome.Failure
			return Failure
		}
	}
	task.State = TaskOver
	s.Lost = append(s.Lost, task.Object)
	if outcome.Verdict != StepUnresolved {
		s.drop("failed")
	}
	return Failure
}

// The names under which people see the steps of a plan.
const (
	Knowledge = "knowledge"
	Tool      = "tool"
	Model     = "model"
	Action    = "action"
)

// name returns the one under which people see a step.
func (t *Task) name() string {
	switch {
	case t.Kind == Thinking:
		return Model
	case t.Kind == Writing:
		return Action
	case t.Crossing == actions:
		return Tool
	}
	return Knowledge
}

// record writes down how far a step is.
func (s *Session) record(task *Task, result, reason, by string, now time.Time) {
	s.writes.Steps = append(s.writes.Steps, Step{
		Number: task.Step, Kind: task.name(), Target: task.Target, Result: result, Reason: reason, By: by,
		Attempt: task.Attempt, Marks: s.Marks, Began: task.Began, Took: now.Sub(task.Began).Milliseconds(),
		Text: task.Text,
	})
}
