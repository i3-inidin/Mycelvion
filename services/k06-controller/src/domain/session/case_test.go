// Tests of what only sessions of mode test have.

package session_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/marks"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

func TestAnInputThatTheAgentMustNotHaveEndsTheTest(t *testing.T) {
	made := starting(t, func(basis *session.Basis) { basis.Mode = session.Test })
	made.Reject(&marks.Refusal{Mark: marks.Untrusted}, start)
	if made.State != session.Ended || made.EndReason != session.Failed || made.Fault != "" ||
		made.Error != "k06.forbidden.rule_of_two" {
		t.Errorf("%+v", made)
	}
	facts := made.Take().Facts
	if len(facts) != 2 || facts[0].Refused != marks.Untrusted || facts[1].Change != session.Over {
		t.Errorf("others hear %+v", facts)
	}
}

// tested returns a running test with a plan that no K02 has signed.
func tested(t *testing.T, items ...session.Item) *session.Session {
	t.Helper()
	made := running(t, func(basis *session.Basis) { basis.Mode, basis.Scopes = session.Test, nil })
	file(t, made, items...)
	return made
}

func TestATestReadsWithToolsAndNobodyHasSignedItsPlan(t *testing.T) {
	tool := read
	tool.Crossing, tool.Action = "k11", "calendar.read"
	made := tested(t, tool)
	made.Take()
	run(t, made, 1, session.Outcome{})
	file(t, made, read)
	made.End(session.Done, start)
	writes := made.Take()
	if writes.Steps[1].Kind != session.Tool || writes.Steps[1].Result != session.OK {
		t.Errorf("%+v", writes.Steps)
	}
	if slices.ContainsFunc(writes.Closings, func(closing session.Closing) bool {
		return closing.Kind == session.PlanOpen
	}) {
		t.Errorf("K02 hears of a plan that it does not know: %+v", writes.Closings)
	}
}

func TestARefusedStepIsOver(t *testing.T) {
	second := read
	second.Number = 2
	made := tested(t, write, second)
	made.Profile = []marks.Mark{marks.Sensitive}
	made.Take()
	until := start.Add(time.Minute)
	_, refused := errors.AsType[*marks.Refusal](made.Try(use(made, 1), classes, start, until))
	steps := made.Take().Steps
	if !refused || len(steps) != 1 || steps[0].By != session.ByRuleOfTwo || steps[0].Result != session.Refusal {
		t.Fatalf("%v, %+v", refused, steps)
	}
	if err := made.Deny(use(made, 2), session.ByDefinition, "forbidden.plan", start); err != nil {
		t.Fatal(err)
	}
	last := made.Take().Steps[0]
	if last.Number != 2 || last.By != session.ByDefinition || last.Reason != "k06.forbidden.plan" {
		t.Errorf("%+v", last)
	}
	if err := made.Deny(use(made, 2), session.ByDefinition, "forbidden.plan", start); !errors.Is(err, session.ErrPlan) {
		t.Errorf("once more: %v", err)
	}
}

// The agent is told the replies of its case, and a question counts as a step.
func TestQuestionsUseUpSteps(t *testing.T) {
	made := tested(t)
	for left := made.Remaining().Steps; left > 0; left-- {
		must(t, made.Reply(wire.NewID(), wire.NewID(), start))
	}
	if err := made.Silence(wire.NewID(), start); !errors.Is(err, session.ErrUsedUp) || made.State == session.Ended {
		t.Errorf("%s, %v", made.State, err)
	}
	if made.Replies != made.Told || made.Steps != made.Planned {
		t.Errorf("%d replies, %d told, %d steps of %d", made.Replies, made.Told, made.Steps, made.Planned)
	}
}
