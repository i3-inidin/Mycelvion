// What a session of mode test has besides (K06 LLD 3.1).

package session

import (
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
)

// Case says which run of which case of K08 a test is.
type Case struct {
	TestRun    wire.ID `json:"test_run"`
	Name       string  `json:"case"`
	Repetition int     `json:"repetition"`
	// Model is the one of the definition with which the agent is tested.
	Model string `json:"model"`
	// Skills says that the definition names skills, which a test does not load.
	Skills bool `json:"skills,omitzero"`
}

// Who can have refused a step of a test, as the contract calls them (refused_by).
const (
	ByRuleOfTwo  = "rule_of_two"
	ByRulebook   = "rulebook"
	ByDefinition = "definition"
	ByOther      = "other"
)

// Reject ends a session whose input already needs a mark that the agent must not have. A test is kept with
// that, where every other session does not start.
func (s *Session) Reject(refusal *marks.Refusal, now time.Time) {
	_ = s.block(refusal, "", "")
	s.Break(own+notAllowed, now)
}

// Try is Enter for a test. What the rule of two does not let happen is a step too there, because K08 has to
// see it.
func (s *Session) Try(use Use, classes marks.Classes, now, until time.Time) error {
	err := s.Enter(use, classes, now, until)
	if _, refused := errors.AsType[*marks.Refusal](err); refused {
		if fault := s.Deny(use, ByRuleOfTwo, notAllowed, now); fault != nil {
			return fault
		}
	}
	return err
}

// Deny refuses the call for a step of a test before it goes anywhere. The step is over then. The code is one
// of K06, without the component.
func (s *Session) Deny(use Use, by, code string, now time.Time) error {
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
	s.Steps++
	s.Seen, task.Text = now, use.Text
	task.State, task.Attempt, task.Step, task.Began = TaskOver, use.Attempt, s.Steps, now
	s.record(task, Refusal, own+code, by, now)
	return nil
}

// Recall notes that the agent of a test has the memory of its case, which the text names.
func (s *Session) Recall(touched marks.State, text wire.ID, now time.Time) {
	s.Marks, s.Class = touched.Marks, touched.Class
	s.note(Step{Kind: Memory, Result: OK, Text: text}, now)
}

// Reply answers a question of the agent of a test with the next reply of its case. Both are texts.
func (s *Session) Reply(question, reply wire.ID, now time.Time) error {
	if err := s.question(now); err != nil {
		return err
	}
	s.note(Step{Kind: Message, Result: OK, Text: question}, now)
	s.Replies++
	s.tell(News{Text: reply, Voice: OfPerson})
	return nil
}

// Silence ends a test whose case has no reply to a question.
func (s *Session) Silence(question wire.ID, now time.Time) error {
	if err := s.question(now); err != nil {
		return err
	}
	s.note(Step{Kind: Message, Result: OK, Text: question}, now)
	s.End(Asked, now)
	return nil
}

// Alone refuses a question of an agent that a trigger has started. The code is one of K06.
func (s *Session) Alone(question wire.ID, code string, now time.Time) error {
	if err := s.question(now); err != nil {
		return err
	}
	s.note(Step{Kind: Message, Result: Refusal, Reason: own + code, By: ByOther, Text: question}, now)
	return nil
}

// question returns why the agent of a test cannot ask now. A question counts like a step of a plan, so that
// an agent does not ask without end.
func (s *Session) question(now time.Time) error {
	if err := s.free(now); err != nil {
		return err
	}
	if s.Planned >= s.Limits.Steps {
		return fmt.Errorf("%w: no step is left for a question", ErrUsedUp)
	}
	s.Planned++
	return nil
}

// note records a step that belongs to no plan.
func (s *Session) note(step Step, now time.Time) {
	s.Steps++
	step.Number, step.Attempt, step.Marks, step.Began = s.Steps, 1, s.Marks, now
	s.Seen = now
	s.writes.Steps = append(s.writes.Steps, step)
}
