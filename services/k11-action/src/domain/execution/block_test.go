package execution_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

func (w *world) Heard(ctx context.Context, begun execution.Execution) (bool, error) {
	// The time to wait can end during any look. Only a caller who leaves must not end it.
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		w.alone(ctx)
	}
	if begun.Guardian != "k20-smtp" {
		w.t.Errorf("waits for guardian %q", begun.Guardian)
	}
	second := w.wasAsked("heard")
	return second && w.stopped != nil, w.ask("heard")
}

func (w *world) Settle(ctx context.Context, settled execution.Execution) (execution.Execution, error) {
	w.alone(ctx)
	if err := w.ask("settle"); err != nil {
		return execution.Execution{}, err
	}
	if w.stopped != nil {
		settled = settled.Against(*w.stopped)
	}
	w.settled = append(w.settled, settled)
	return settled, nil
}

// stop returns what the guardian of the mail says when it has stopped it.
func (w *world) stop() execution.Block {
	return execution.Block{Token: w.declared.Token.ID, Guardian: "k20-smtp", Reason: "limit"}
}

// isInDoubt reports whether the log has an error that names an execution and its token.
func isInDoubt(log string, made execution.Execution) bool {
	return strings.Contains(log, "level=ERROR") && strings.Contains(log, string(made.ID)) &&
		strings.Contains(log, string(made.Declared.Token.ID))
}

// hasLeftNothing reports whether an execution says why it was blocked, and nothing that needs an action.
func hasLeftNothing(made execution.Execution) bool {
	return made.BlockReason == "limit" && made.Reference == "" && made.Parameters == nil && !made.Counts()
}

// A guardian that has sent nothing knows better than the answer that K11 has got. If both know something and
// they contradict each other, nobody knows.
func TestWhatAGuardianHasStoppedIsBlocked(t *testing.T) {
	blocked := ended{execution.Blocked, "", true}
	for name, each := range map[string]struct {
		said   execution.State
		wanted ended
	}{
		"the answer says so too": {execution.Blocked, blocked},
		"the tool has refused":   {execution.Failed, blocked},
		"the answer was lost":    {execution.Unresolved, blocked},
		"the tool has done it":   {execution.Done, ended{execution.Unresolved, declaration.Internal, true}},
	} {
		t.Run(name, func(t *testing.T) {
			w, log := newWorld(t), &strings.Builder{}
			w.executor.Log = slog.New(slog.NewTextHandler(log, nil))
			w.admission.Manifest.Outcome.Guarantee = installation.Idempotent
			said := w.stop()
			w.stopped, w.said = &said, execution.Outcome{State: each.said, Reference: "<1@example.org>", Status: "250"}
			made := w.endsWith(each.wanted)
			if made.Receipt.Hash == "" || w.wasAsked("heard") != (each.said == execution.Blocked) {
				t.Errorf("made %+v, asked %q", made, w.asked)
			}
			// The tool does the same request only once, and still nobody may try again.
			if made.End().Repeatable || made.Contradicted != (each.said == execution.Done) || made.ResolvedBy != "" {
				t.Errorf("made %+v", made)
			}
			answered := each.said == execution.Done || each.said == execution.Failed
			if answered != isInDoubt(log.String(), made) || !answered && log.Len() > 0 {
				t.Errorf("logged %q", log)
			}
			if made.State == execution.Blocked && !hasLeftNothing(made) {
				t.Errorf("made %+v", made)
			}
		})
	}
}

func TestOnlyTheGuardianOfTheActionCanSayThatItIsBlocked(t *testing.T) {
	for name, change := range map[string]func(said *execution.Block){
		"another guardian": func(said *execution.Block) { said.Guardian = "k20-web" },
		"another token":    func(said *execution.Block) { said.Token = wire.NewID() },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			said := w.stop()
			change(&said)
			w.stopped, w.said.State = &said, execution.Blocked
			w.endsWith(ended{execution.Unresolved, declaration.Timeout, true})
		})
	}
}

func TestWhatK11HasNotSentIsNotBlocked(t *testing.T) {
	w := newWorld(t)
	said := w.stop()
	w.stopped, w.failures["consume"] = &said, down
	w.endsWith(ended{execution.Failed, declaration.NotExecuted, false})
}

// K11 does not wait longer for a statement than it has time, and an outage does not cost the outcome.
func TestWithoutAStatementABlockIsOnlyAClaim(t *testing.T) {
	for _, failure := range []error{nil, down} {
		w := newWorld(t)
		w.said.State, w.failures["heard"], w.failures["heard again"] = execution.Blocked, failure, failure
		w.endsWith(ended{execution.Unresolved, declaration.Timeout, true})
		if !w.wasAsked("heard again") {
			t.Errorf("%v: looked only once", failure)
		}
	}
}

// The fourth look would come at the very moment at which the time to wait is over.
func TestK11DoesNotLookAgainWhenItsTimeIsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		w.said.State, w.executor.Hearing = execution.Blocked, 300*time.Millisecond
		w.endsWith(ended{execution.Unresolved, declaration.Timeout, true})
		looks := 0
		for _, question := range w.asked {
			if strings.HasPrefix(question, "heard") {
				looks++
			}
		}
		if looks != 3 {
			t.Errorf("looked %d times", looks)
		}
	})
}

func TestOneErrorDoesNotEndTheWaitForAStatement(t *testing.T) {
	w := newWorld(t)
	said := w.stop()
	w.stopped, w.said.State, w.failures["heard"] = &said, execution.Blocked, down
	w.endsWith(ended{execution.Blocked, "", true})
}

func TestK11WaitsForAStatementAlsoWhenNobodySaysHowLong(t *testing.T) {
	w := newWorld(t)
	said := w.stop()
	w.executor.Hearing = 0
	w.stopped, w.said.State = &said, execution.Blocked
	w.endsWith(ended{execution.Blocked, "", true})
	if !w.wasAsked("heard again") {
		t.Error("looked only once")
	}
}

func TestAStoppedInstanceDoesNotCostTheStatement(t *testing.T) {
	w := newWorld(t)
	said := w.stop()
	w.used, w.stopped = true, &said
	w.abandoned = []execution.Execution{{
		ID: wire.NewID(), Declared: w.declared, State: execution.Sending, Guardian: "k20-smtp",
		Guarantee: installation.Unverifiable, Receipt: execution.Receipt{Hash: "sha256:1"},
	}}
	if err := w.executor.Finish(t.Context()); err != nil || w.settled[0].State != execution.Blocked {
		t.Errorf("%v, settled %+v", err, w.settled)
	}
}

func TestALateStatementResolvesOnlyWhatNobodyKnows(t *testing.T) {
	w := newWorld(t)
	later := noon.Add(time.Hour)
	const lost = execution.Unresolved
	alone, followed := execution.Beside{}, execution.Beside{Followed: true}
	for name, each := range map[string]struct {
		state    execution.State
		guardian string
		other    execution.Beside
		wanted   execution.State
		err      error
	}{
		"unresolved":               {lost, "k20-smtp", alone, execution.Blocked, nil},
		"from another guardian":    {lost, "k20-web", alone, lost, nil},
		"after the second attempt": {lost, "k20-smtp", followed, lost, execution.ErrFollowed},
		"of the second attempt":    {lost, "k20-smtp", execution.Beside{MayHaveActed: true}, lost, nil},
		"done":                     {execution.Done, "k20-smtp", alone, execution.Done, execution.ErrContradiction},
		"refused by the tool":      {execution.Failed, "k20-smtp", alone, execution.Failed, execution.ErrContradiction},
		"blocked already":          {execution.Blocked, "k20-smtp", alone, execution.Blocked, nil},
		"still on its way":         {execution.Sending, "k20-smtp", alone, execution.Sending, nil},
		"resolved by a person":     {"not_executed", "k20-smtp", alone, "not_executed", nil},
		"given up by a person":     {"unknown", "k20-smtp", alone, "unknown", nil},
	} {
		t.Run(name, func(t *testing.T) {
			stored := execution.Execution{
				Declared: w.declared, State: each.state, Reason: declaration.Timeout, Guardian: "k20-smtp", Ended: noon,
				Receipt:  execution.Receipt{Hash: "sha256:1"},
				Evidence: wire.EvidenceRef{Sequence: 3}, StepEvidence: wire.EvidenceRef{Sequence: 4},
			}
			said := w.stop()
			said.Guardian = each.guardian
			made, err := stored.Resolved(said, each.other, later)
			if made.State != each.wanted || !errors.Is(err, each.err) {
				t.Fatalf("%s, %v", made.State, err)
			}
			isNew := made.State != each.state
			if made.Ended.Equal(later) != isNew || (made.Evidence.Sequence == 0) != isNew ||
				(made.StepEvidence.Sequence == 0) != isNew || (made.BlockReason == "limit") != isNew ||
				(made.ResolvedBy == "guardian") != isNew {
				t.Errorf("%+v", made)
			}
		})
	}
}

// Nothing was sent, so nobody contradicts the guardian. And once somebody has to look, another statement does
// not take that back.
func TestALateStatementAddsNothing(t *testing.T) {
	w := newWorld(t)
	for name, each := range map[string]struct {
		stored execution.Execution
		err    error
	}{
		"to what was not sent": {execution.Execution{State: execution.Failed, Reason: declaration.NotExecuted}, nil},
		"to a contradiction": {
			execution.Execution{State: execution.Unresolved, Reason: declaration.Internal, Contradicted: true},
			execution.ErrContradiction,
		},
		"to a second attempt that was not sent": {
			execution.Execution{State: execution.Unresolved, Reason: declaration.NotExecuted, Doubted: true}, nil,
		},
		"to a second attempt that the tool has refused": {
			execution.Execution{
				State: execution.Unresolved, Reason: declaration.TargetError, Doubted: true,
				Receipt: execution.Receipt{Hash: "sha256:1"},
			},
			execution.ErrContradiction,
		},
		"to a contradiction that a person has resolved": {
			execution.Execution{State: "not_executed", Contradicted: true}, nil,
		},
	} {
		each.stored.Declared, each.stored.Guardian = w.declared, "k20-smtp"
		made, err := each.stored.Resolved(w.stop(), execution.Beside{}, noon)
		if !errors.Is(err, each.err) || made.State != each.stored.State || made.BlockReason != "" {
			t.Errorf("%s: %+v, %v", name, made, err)
		}
	}
}

// forgetful is a world whose database stores the outcome, but its answer gets lost.
type forgetful struct{ *world }

func (f *forgetful) Settle(_ context.Context, settled execution.Execution) (execution.Execution, error) {
	if f.known != nil {
		return execution.Execution{}, declaration.ErrOvertaken
	}
	stored := settled.Against(*f.stopped)
	f.known = &stored
	return execution.Execution{}, down
}

func TestALostAnswerOfTheDatabaseDoesNotHideAContradiction(t *testing.T) {
	for answered, stored := range map[execution.State]execution.State{
		execution.Done: execution.Unresolved, execution.Failed: execution.Blocked,
	} {
		w, log := newWorld(t), &strings.Builder{}
		said := w.stop()
		w.stopped, w.said.State = &said, answered
		w.executor.Records, w.executor.Log = &forgetful{world: w}, slog.New(slog.NewTextHandler(log, nil))
		made, err := w.execute(w.order())
		if err != nil || made.State != stored || !isInDoubt(log.String(), made) {
			t.Errorf("%s: %+v, %v, logged %q", answered, made, err, log)
		}
	}
}
