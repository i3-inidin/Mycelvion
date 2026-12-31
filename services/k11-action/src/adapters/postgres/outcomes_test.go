package postgres_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

func TestAnOutcomeEndsTheAttempt(t *testing.T) {
	made := open(t)
	for _, each := range []struct {
		state  execution.State
		reason string
	}{{execution.Done, ""}, {execution.Failed, declaration.TargetError}, {execution.Unresolved, declaration.Timeout}} {
		key := string(each.state)
		settled := made.ended(made.send(key), each.state, each.reason)
		settled.Reference, settled.Status = "<1@example.org>", "250"
		if _, err := made.executions[1].Settle(t.Context(), settled); err != nil {
			t.Fatal(err)
		}
		alike(t, made.known(key), settled)
		ended := made.count(`SELECT count(*) FROM attempt WHERE plan = $1 AND ending->>'result' = $2
  AND coalesce(ending->>'reason', '') = $3`, string(settled.Declared.Attempt.Plan), key, each.reason)
		if ended != 1 {
			t.Errorf("the attempt of what is %s has not ended with it", key)
		}
		// Only a person who may have to find out gets to see the parameters again.
		kept := made.count("SELECT count(*) FROM execution WHERE request = $1 AND parameters IS NOT NULL", key)
		if (kept == 1) != (each.state == execution.Unresolved) {
			t.Errorf("%d parameters are kept of what is %s", kept, key)
		}
	}
	readable := made.count("SELECT count(*) FROM execution WHERE concat(record, parameters) LIKE '%ben@example.org%'")
	if len(made.settled) != 3 || readable != 0 {
		t.Errorf("told of %d outcomes, %d parameters can be read", len(made.settled), readable)
	}
}

func TestTheFirstOutcomeCounts(t *testing.T) {
	made := open(t)
	begun := made.send("one")
	var settled atomic.Int32
	together(6, func(index int) {
		outcome := made.ended(begun, execution.Done, "")
		if index%2 == 1 {
			outcome = made.ended(begun, execution.Unresolved, declaration.Internal)
		}
		_, err := made.executions[index%2].Settle(t.Context(), outcome)
		switch {
		case err == nil:
			settled.Add(1)
		case !errors.Is(err, declaration.ErrOvertaken):
			t.Error(err)
		}
	})
	if settled.Load() != 1 || len(made.settled) != 1 || made.known("one").State != made.settled[0].State {
		t.Errorf("%d outcomes, told of %d", settled.Load(), len(made.settled))
	}
}

func TestNoOutcomeWithoutItsJournal(t *testing.T) {
	made, down := open(t), errors.New("no journal")
	settled := made.ended(made.send("one"), execution.Done, "")
	made.breaks(down)
	if _, err := made.executions[0].Settle(t.Context(), settled); !errors.Is(err, down) {
		t.Errorf("%v", err)
	}
	if state := made.known("one").State; state != execution.Sending {
		t.Errorf("the execution is %s", state)
	}
	made.breaks(nil)
	if _, err := made.executions[0].Settle(t.Context(), settled); err != nil {
		t.Error(err)
	}
}

func TestAnOutcomeHasItsProofs(t *testing.T) {
	made, down := open(t), errors.New("k13 does not answer")
	settled := made.ended(made.send("one"), execution.Done, "")
	if _, _, err := made.executions[0].Settled(t.Context(), settled.ID); err == nil {
		t.Error("proven before it is there")
	}
	if _, err := made.executions[0].Settle(t.Context(), settled); err != nil {
		t.Fatal(err)
	}
	made.breaks(down)
	if _, _, err := made.executions[0].Settled(t.Context(), settled.ID); !errors.Is(err, down) {
		t.Errorf("%v", err)
	}
	made.breaks(nil)
	outcome, step, err := made.executions[0].Settled(t.Context(), settled.ID)
	if err != nil || outcome != entry(11) || step != entry(12) {
		t.Errorf("%+v, %+v, %v", outcome, step, err)
	}
	if found := made.known("one"); found.Evidence != entry(11) || found.StepEvidence != entry(12) {
		t.Errorf("%+v, %+v", found.Evidence, found.StepEvidence)
	}
}

func TestAnotherInstanceFindsWhatIsLeft(t *testing.T) {
	made := open(t)
	older := made.send("older")
	made.wait(time.Second)
	old := made.send("old")
	if _, err := made.executions[0].Settle(t.Context(), made.ended(made.send("done"), execution.Done, "")); err != nil {
		t.Fatal(err)
	}
	made.wait(time.Minute)
	made.send("new")
	made.wait(time.Minute)
	left, err := made.executions[1].Abandoned(t.Context(), made.now())
	if err != nil {
		t.Fatal(err)
	}
	var found []wire.ID
	for _, each := range left {
		found = append(found, each.ID)
	}
	if !slices.Equal(found, []wire.ID{older.ID, old.ID}) {
		t.Fatalf("%v", found)
	}
	alike(t, left[0], older)
	if left[0].Declared.Token.ID != older.Declared.Token.ID || left[0].Declared.Run != run {
		t.Errorf("%+v", left[0].Declared)
	}
}

// recanted returns a declaration that the rules do not allow any more.
func recanted(declared declaration.Declaration) declaration.Declaration {
	refused := denied(declared, declaration.StepRules)
	refused.Reservation, refused.Token.Text = "", ""
	return refused
}

func TestAPermissionIsTakenBackOnce(t *testing.T) {
	made := open(t)
	declared := made.permit("one")
	if err := made.executions[0].Recant(t.Context(), recanted(declared)); err != nil {
		t.Fatal(err)
	}
	found := made.find(declared.ID)
	if found.State != declaration.Denied || found.Decision.Step != declaration.StepRules ||
		found.Decision.StepEvidence != entry(2) || found.Reservation != "" {
		t.Errorf("%+v", found)
	}
	if count := made.count("SELECT count(*) FROM declaration WHERE token IS NOT NULL"); count != 0 {
		t.Error("the action token is still there")
	}
	if len(made.refused) != 1 || made.refused[0].Token.ID != declared.Token.ID {
		t.Errorf("told of %+v", made.refused)
	}
	sent := made.send("two").Declared
	for _, late := range []declaration.Declaration{declared, sent} {
		if err := made.executions[1].Recant(t.Context(), recanted(late)); !errors.Is(err, declaration.ErrState) {
			t.Errorf("%s: %v", late.Key, err)
		}
	}
}

func TestExecutionsGoWithTheirDeclarations(t *testing.T) {
	made := open(t)
	for key, state := range map[string]execution.State{"known": execution.Done, "unknown": execution.Unresolved} {
		if _, err := made.executions[0].Settle(t.Context(), made.ended(made.send(key), state, "")); err != nil {
			t.Fatal(err)
		}
	}
	made.send("sending")
	made.wait(31 * 24 * time.Hour)
	if err := made.instances[0].Clean(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := made.count("SELECT count(*) FROM execution WHERE request IN ('unknown', 'sending')"); count != 2 {
		t.Errorf("%d of 2 without a known outcome are left", count)
	}
	if count := made.count("SELECT count(*) FROM execution"); count != 2 {
		t.Errorf("%d executions are left", count)
	}
}
