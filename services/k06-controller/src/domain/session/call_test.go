// Tests of the calls for the steps of a plan: every way a step can take.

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

func TestAStepRuns(t *testing.T) {
	made := planned(t, read)
	must(t, enter(made, use(made, 1)))
	touched := marks.State{Marks: marks.Set{Sensitive: true}, Class: "confidential"}
	must(t, made.Settle(session.Outcome{Touched: touched, Cost: 1200}, start.Add(2*time.Second)))
	if made.Marks != touched.Marks || made.Class != "confidential" || made.Spent != 1200 || made.Call != nil {
		t.Errorf("%+v, %s, %d", made.Marks, made.Class, made.Spent)
	}
	steps := made.Take().Steps
	if len(steps) != 2 || steps[0].Result != session.Undecided || steps[1].Result != session.OK {
		t.Fatalf("%+v", steps)
	}
	last := steps[1]
	if last.Number != 1 || last.Kind != "knowledge" || last.Took != 2000 || last.Marks != touched.Marks {
		t.Errorf("%+v", last)
	}
}

func TestAStepRunsOnce(t *testing.T) {
	made := planned(t, read)
	exchange, err := made.Exchange(made.Plan.ID, 1, start)
	step := string(made.Plan.ID) + "/1"
	if err != nil || exchange.Audience != "k09" || exchange.Step != step || exchange.Attempt != 1 {
		t.Fatalf("%+v, %v", exchange, err)
	}
	must(t, enter(made, use(made, 1)))
	if err = enter(made, use(made, 1)); !errors.Is(err, session.ErrBusy) {
		t.Errorf("two at a time: %v", err)
	}
	must(t, made.Settle(session.Outcome{}, start))
	if err = enter(made, use(made, 1)); !errors.Is(err, session.ErrPlan) {
		t.Errorf("once more: %v", err)
	}
	if _, err = made.Exchange(made.Plan.ID, 1, start); !errors.Is(err, session.ErrPlan) {
		t.Errorf("another token: %v", err)
	}
}

func TestACallIsWhatThePlanSays(t *testing.T) {
	for name, change := range map[string]func(*session.Use){
		"plan":    func(use *session.Use) { use.Plan = wire.NewID() },
		"number":  func(use *session.Use) { use.Number = 2 },
		"zero":    func(use *session.Use) { use.Number = 0 },
		"attempt": func(use *session.Use) { use.Attempt = 2 },
		"kind":    func(use *session.Use) { use.Kind = session.Thinking },
		"action":  func(use *session.Use) { use.Action = "calendar.delete" },
		"target":  func(use *session.Use) { use.Target = "graph:calendar/other" },
		"class":   func(use *session.Use) { use.Class = "public" },
	} {
		made := planned(t, write)
		call := use(made, 1)
		change(&call)
		if err := enter(made, call); !errors.Is(err, session.ErrPlan) || made.Marks.External || made.Call != nil {
			t.Errorf("another %s: %v", name, err)
		}
	}
	made := planned(t, write)
	late := start.Add(20 * time.Minute)
	if err := made.Enter(use(made, 1), classes, late, late); !errors.Is(err, session.ErrPlan) {
		t.Errorf("after the time of the plan: %v", err)
	}
}

func TestAFailedStepHasOneMoreAttempt(t *testing.T) {
	made := planned(t, write)
	id := made.Plan.ID
	run(t, made, 1, session.Outcome{Verdict: session.StepFailed, Failure: failure, Reason: "k11.halted.halt"})
	exchange, err := made.Exchange(id, 1, start)
	if err != nil || exchange.Attempt != 2 || exchange.Failure != failure {
		t.Fatalf("%+v, %v", exchange, err)
	}
	made.Take()
	run(t, made, 1, session.Outcome{Verdict: session.StepFailed, Failure: failure})
	writes := made.Take()
	want := []session.Closing{{Kind: session.PlanOpen, Name: string(id), Outcome: "failed"}}
	if made.Plan != nil || !slices.Equal(writes.Closings, want) || writes.Steps[1].Attempt != 2 {
		t.Errorf("%+v", writes)
	}
	if err = propose(made, write); !errors.Is(err, session.ErrPlan) || session.Stays(err) {
		t.Errorf("the same in a new plan: %v", err)
	}
	must(t, propose(made, read))
	unproven := planned(t, write)
	run(t, unproven, 1, session.Outcome{Verdict: session.StepFailed})
	if unproven.Plan != nil {
		t.Error("a second attempt without the entry of the first")
	}
}

func TestSomeStepsHaveNoSecondAttempt(t *testing.T) {
	second := read
	second.Number = 2
	for name, test := range map[string]struct {
		verdict session.Verdict
		result  string
		goesOn  bool
		lost    bool
	}{
		"refused":    {verdict: session.StepRefused, result: session.Refusal, goesOn: true},
		"wrong":      {verdict: session.StepWrong, result: session.Failure, goesOn: true},
		"unresolved": {verdict: session.StepUnresolved, result: session.Failure, goesOn: true, lost: true},
		"lost":       {verdict: session.StepLost, result: session.Failure, lost: true},
	} {
		made := planned(t, write, second)
		run(t, made, 1, session.Outcome{Verdict: test.verdict, Failure: failure})
		steps := made.Take().Steps
		if steps[len(steps)-1].Result != test.result || (len(made.Lost) == 1) != test.lost {
			t.Errorf("%s: %+v, %v", name, steps, made.Lost)
		}
		if (made.Plan != nil) != test.goesOn {
			t.Errorf("%s: the plan is %+v", name, made.Plan)
		}
		if test.goesOn {
			run(t, made, 2, session.Outcome{})
			if err := enter(made, use(made, 1)); !errors.Is(err, session.ErrPlan) {
				t.Errorf("%s once more: %v", name, err)
			}
		}
	}
}

func TestADeclarationGoesOn(t *testing.T) {
	made := planned(t, write)
	declaration := wire.NewID()
	for range 2 {
		run(t, made, 1, session.Outcome{Verdict: session.StepGoesOn, Declaration: declaration})
	}
	if !made.Marks.External || !slices.Equal(made.Pending, []wire.ID{declaration}) || made.Steps != 1 {
		t.Errorf("%+v, %v, %d steps", made.Marks, made.Pending, made.Steps)
	}
	if _, err := made.Exchange(made.Plan.ID, 1, start); !errors.Is(err, session.ErrPlan) {
		t.Errorf("another token for an attempt that goes on: %v", err)
	}
	run(t, made, 1, session.Outcome{})
	if made.Plan.Tasks[0].State != session.TaskDone || made.Plan.Tasks[0].Attempt != 1 {
		t.Errorf("%+v", made.Plan.Tasks[0])
	}
}

func TestAModelGetsNothingBelowItsClass(t *testing.T) {
	below := think
	below.Class = "internal"
	made := planned(t, below)
	made.Class = "confidential"
	if err := enter(made, use(made, 1)); !errors.Is(err, session.ErrPlan) {
		t.Errorf("%v", err)
	}
	if err := propose(made, below); !errors.Is(err, session.ErrPlan) {
		t.Errorf("in a new plan: %v", err)
	}
	next := read
	next.Number = 2
	paid := planned(t, think, next)
	paid.Spent = paid.Limits.Cost
	if err := enter(paid, use(paid, 1)); !errors.Is(err, session.ErrUsedUp) {
		t.Errorf("without money: %v", err)
	}
	must(t, enter(paid, use(paid, 2)))
}

func TestABlockedSessionGoesOn(t *testing.T) {
	made := planned(t, read)
	made.Profile = []marks.Mark{marks.Untrusted}
	made.Take()
	var refusal *marks.Refusal
	for range 2 {
		err := propose(made, write)
		if !errors.As(err, &refusal) || !session.Stays(err) || made.State != session.Blocked || made.Call != nil {
			t.Fatalf("%s, %v", made.State, err)
		}
	}
	held := session.Fact{Change: session.Held, Refused: marks.External, Action: "calendar.create"}
	if facts := made.Take().Facts; !slices.Equal(facts, []session.Fact{held}) || !made.Refused.External {
		t.Errorf("others hear of %+v", facts)
	}
	run(t, made, 1, session.Outcome{})
	if made.State != session.Running {
		t.Errorf("after a step that worked: %s", made.State)
	}
	locked := planned(t, write)
	locked.Profile = []marks.Mark{marks.Untrusted}
	call := use(locked, 1)
	call.Tool = "graph"
	if err := enter(locked, call); !errors.As(err, &refusal) || locked.Call != nil || locked.Marks.External {
		t.Errorf("%v", err)
	}
	if facts := locked.Take().Facts; len(facts) != 1 || facts[0].Tool != "graph" {
		t.Errorf("%+v", facts)
	}
}

func TestTheEndCutsTheCall(t *testing.T) {
	made := planned(t, write)
	plan := string(made.Plan.ID)
	must(t, enter(made, use(made, 1)))
	made.Take()
	made.End(session.Killed, start.Add(time.Second))
	writes := made.Take()
	if len(writes.Steps) != 1 || writes.Steps[0].Result != session.Failure {
		t.Errorf("%+v", writes.Steps)
	}
	if writes.Closings[0].Kind != session.SandboxOpen || writes.Closings[1].Name != plan {
		t.Errorf("%+v", writes.Closings)
	}
	if err := made.Settle(session.Outcome{}, start); !errors.Is(err, session.ErrEnded) || session.Stays(err) {
		t.Errorf("a result after the end: %v", err)
	}
	leaving := planned(t, write)
	must(t, enter(leaving, use(leaving, 1)))
	leaving.Leave(session.Revoked, start)
	err := leaving.Settle(session.Outcome{}, start)
	if !errors.Is(err, session.ErrEnded) || !session.Stays(err) || leaving.EndReason != session.Revoked {
		t.Errorf("%s, %v", leaving.EndReason, err)
	}
	if steps := leaving.Take().Steps; steps[len(steps)-1].Result != session.OK {
		t.Errorf("what has worked before it left: %+v", steps)
	}
}
