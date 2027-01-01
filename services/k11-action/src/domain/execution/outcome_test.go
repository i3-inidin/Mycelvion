package execution_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// ended is what a test expects of an execution that has ended.
type ended struct {
	state  execution.State
	reason string
	// tried says that the adapter was asked.
	tried bool
}

// endsWith carries the mail out and compares what became of it.
func (w *world) endsWith(wanted ended) execution.Execution {
	w.t.Helper()
	made, err := w.execute(w.order())
	if err != nil {
		w.t.Fatal(err)
	}
	if found := (ended{made.State, made.Reason, w.wasAsked("perform")}); found != wanted {
		w.t.Errorf("%+v instead of %+v", found, wanted)
	}
	if w.wasAsked("perform again") || w.wasAsked("consume again") {
		w.t.Errorf("something was done twice: %q", w.asked)
	}
	if len(w.settled) != 1 || w.settled[0].State != wanted.state || !w.settled[0].Ended.Equal(noon) {
		w.t.Errorf("stored %+v", w.settled)
	}
	return made
}

// Only a yes of K19 permits the action. After a no, or without an answer, nothing is sent, and the token
// ends, so that a second attempt is possible.
func TestWithoutAYesOfK19NothingIsSent(t *testing.T) {
	for _, alsoSilent := range []bool{false, true} {
		w := newWorld(t)
		w.failures["consume"] = down
		if alsoSilent {
			w.failures["spent"] = down
		}
		made := w.endsWith(ended{execution.Failed, declaration.NotExecuted, false})
		if !w.wasAsked("spent") || made.Receipt.Hash != "" || made.Counts() || made.Parameters != nil {
			t.Errorf("asked %q, made %+v", w.asked, made)
		}
	}
}

func TestAHaltCountsUntilTheLastMoment(t *testing.T) {
	w := newWorld(t)
	w.failures["halts again"] = problem.Shared("k11").New("halted.halt")
	w.endsWith(ended{execution.Failed, declaration.Halted, false})
}

// Only a halt is recorded as one. An auditor would look in vain for that behind a K18 that is away.
func TestTheAdapterKnowsWhetherAnythingWasSent(t *testing.T) {
	k11 := problem.Shared("k11")
	// through returns what K11 gets when somebody behind the adapter has refused.
	through := func(component, code string) error {
		received := problem.Shared(component[:3]).New(code)
		adapter := k11.New("halted.provider", problem.Via(component, "forward", received))
		return k11.New("halted.provider", problem.Via("k11-adapter-smtp", "performAction", adapter))
	}
	for name, each := range map[string]struct {
		failure error
		reason  string
	}{
		"a halt":                          {k11.New("halted.halt"), declaration.Halted},
		"no state of the halts":           {k11.New("halted.halt_state"), declaration.Halted},
		"a halt at the guardian":          {through("k20-smtp", "halted.halt"), declaration.Halted},
		"no state at the guardian":        {through("k20-smtp", "halted.halt_state"), declaration.Halted},
		"a guardian without keys":         {through("k20-smtp", "halted.keys"), declaration.NotExecuted},
		"a guardian without its evidence": {through("k20-smtp", "halted.evidence"), declaration.NotExecuted},
		"a halt at somebody else":         {through("k18", "halted.halt"), declaration.NotExecuted},
		"no keys":                         {k11.New("halted.keys"), declaration.NotExecuted},
		"no evidence":                     {k11.New("halted.evidence"), declaration.NotExecuted},
		"no tool":                         {k11.New("unavailable.provider"), declaration.NotExecuted},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.failures["perform"] = each.failure
			w.endsWith(ended{execution.Failed, each.reason, true})
		})
	}
}

func TestTheAnswerOfTheToolIsTheOutcome(t *testing.T) {
	const (
		idempotent   = installation.Idempotent
		verifiable   = installation.Verifiable
		unverifiable = installation.Unverifiable
	)
	done := ended{execution.Done, "", true}
	refused := ended{execution.Failed, declaration.TargetError, true}
	lost := ended{execution.Unresolved, declaration.Timeout, true}
	for name, each := range map[string]struct {
		guarantee installation.Guarantee
		said      execution.State
		wanted    ended
		// repeatable says that the second attempt may follow at once, and kept that a person has to find out.
		repeatable, counts, kept bool
	}{
		"done":                                   {unverifiable, execution.Done, done, false, true, false},
		"refused":                                {idempotent, execution.Failed, refused, false, false, false},
		"lost by a tool that proves nothing":     {unverifiable, execution.Unresolved, lost, false, true, true},
		"lost by a tool with a log":              {verifiable, execution.Unresolved, lost, false, true, false},
		"lost by a tool that does nothing twice": {idempotent, execution.Unresolved, lost, true, true, false},
		// Whoever answers in the place of the tool could say so.
		"a block that K20 has not confirmed": {unverifiable, execution.Blocked, lost, false, true, true},
		"an answer that does not exist":      {unverifiable, "perhaps", lost, false, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.admission.Manifest.Outcome.Guarantee = each.guarantee
			w.said = execution.Outcome{State: each.said, Reference: "<1@example.org>", Status: "250"}
			made := w.endsWith(each.wanted)
			if made.Reference != "<1@example.org>" || made.Status != "250" || made.Receipt.Hash == "" {
				t.Errorf("made %+v", made)
			}
			end := made.End()
			wanted := declaration.End{
				Result: declaration.Result(made.State), Reason: made.Reason, Repeatable: each.repeatable,
				Action: "mail.send", Tool: "mail-gateway@1.4.0", Params: w.declared.Params,
			}
			if end != wanted {
				t.Errorf("the attempt ends with %+v instead of %+v", end, wanted)
			}
			if made.Counts() != each.counts || (made.Parameters != nil) != each.kept {
				t.Errorf("counts %t, keeps %s", made.Counts(), made.Parameters)
			}
		})
	}
}

// The tool takes both attempts for one action, so a second one that did nothing says nothing about the first.
func TestASecondAttemptSaysNothingAboutTheFirst(t *testing.T) {
	const lost = execution.Unresolved
	for state, doubted := range map[execution.State]bool{
		execution.Done: false, lost: false, execution.Failed: true, execution.Blocked: true,
	} {
		stored := execution.Execution{State: state, Guarantee: installation.Idempotent}
		stored.Declared.Attempt.Number = 2
		made := stored.Following()
		if (made.State == lost) != (state != execution.Done) || made.Doubted != doubted || made.End().Repeatable {
			t.Errorf("%s becomes %+v", state, made)
		}
		// K16 has counted the first attempt already.
		if made.Counts() == doubted {
			t.Errorf("%s counts: %t", state, made.Counts())
		}
	}
}

// Only this instance knows what the tool has said, so a short outage of the database must not cost the
// outcome: a person would have to find out what K11 knew already.
func TestTheOutcomeOutlivesAShortOutage(t *testing.T) {
	w := newWorld(t)
	w.failures["settle"] = down
	if made := w.endsWith(ended{execution.Done, "", true}); made.Evidence.Sequence != 3 || !w.wasAsked("settle again") {
		t.Errorf("made %+v, asked %q", made, w.asked)
	}
}

func TestTheOutcomeThatIsStoredCounts(t *testing.T) {
	w := newWorld(t)
	w.failures["settle"] = declaration.ErrOvertaken
	w.executor.Records = &overtaken{world: w}
	made, err := w.execute(w.order())
	if err != nil || made.State != execution.Unresolved || made.Reason != declaration.Internal {
		t.Errorf("%+v, %v", made, err)
	}
}

// overtaken is a world in which somebody else has settled the execution in the meantime.
type overtaken struct{ *world }

func (o *overtaken) Settle(ctx context.Context, settled execution.Execution) (execution.Execution, error) {
	settled.State, settled.Reason = execution.Unresolved, declaration.Internal
	o.known = &settled
	return o.world.Settle(ctx, settled)
}

// The outcome is stored, but as long as nothing proves it, it is no answer.
func TestAnOutcomeWithoutItsProofIsNoAnswer(t *testing.T) {
	w := newWorld(t)
	w.failures["proven"] = down
	if _, err := w.execute(w.order()); !errors.Is(err, down) || len(w.settled) != 1 {
		t.Fatalf("%v, stored %+v", err, w.settled)
	}
	w.known, w.asked, w.failures = &w.settled[0], nil, nil
	made, err := w.execute(w.order())
	if err != nil || made.State != execution.Done || made.StepEvidence.Sequence != 4 {
		t.Errorf("the same request later: %+v, %v", made, err)
	}
	if !slices.Equal(w.asked, []string{"known", "proven"}) {
		t.Errorf("asked %q", w.asked)
	}
}

func TestWhatAStoppedInstanceLeavesIsSettled(t *testing.T) {
	unsent := ended{execution.Failed, declaration.NotExecuted, false}
	lost := ended{execution.Unresolved, declaration.Internal, false}
	for name, each := range map[string]struct {
		used     bool
		failures map[string]error
		wanted   []ended
		fails    bool
	}{
		"before the use of the token":  {false, nil, []ended{unsent}, false},
		"after the use of the token":   {true, nil, []ended{lost}, false},
		"while K19 does not answer":    {true, map[string]error{"spent": down}, nil, true},
		"settled by somebody else":     {true, map[string]error{"settle": declaration.ErrOvertaken}, nil, false},
		"and nobody can write it down": {true, map[string]error{"settle": down}, nil, true},
		"and nobody can find it":       {true, map[string]error{"abandoned": down}, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.used, w.failures = each.used, each.failures
			w.abandoned = []execution.Execution{{
				ID: "0194b0a0-0000-7000-8000-000000000042", Declared: w.declared, State: execution.Sending,
				Guarantee: installation.Unverifiable, Parameters: []byte(toBen),
				Receipt: execution.Receipt{Hash: "sha256:1"},
			}}
			if err := w.executor.Finish(t.Context()); (err != nil) != each.fails {
				t.Fatalf("finished with %v", err)
			}
			var found []ended
			for _, settled := range w.settled {
				found = append(found, ended{settled.State, settled.Reason, w.wasAsked("perform")})
				if (settled.Parameters != nil) != each.used || !settled.Ended.Equal(noon) {
					t.Errorf("settled %+v", settled)
				}
			}
			if !slices.Equal(found, each.wanted) {
				t.Errorf("%+v instead of %+v", found, each.wanted)
			}
		})
	}
}
