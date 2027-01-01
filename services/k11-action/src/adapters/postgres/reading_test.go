package postgres_test

import (
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

// seen returns an execution as the second instance finds it by its ID.
func (s *stage) seen(id wire.ID) execution.Execution {
	s.t.Helper()
	found, err := s.executions[1].Execution(s.t.Context(), id)
	if err != nil {
		s.t.Fatal(err)
	}
	return found
}

func TestAnExecutionIsFoundByItsID(t *testing.T) {
	made := open(t)
	stored := made.settle(made.send("one"), execution.Done, "")
	stored.Evidence, stored.StepEvidence = entry(11), entry(12)
	alike(t, made.seen(stored.ID), stored)
	if _, err := made.executions[0].Execution(t.Context(), wire.NewID()); !errors.Is(err, declaration.ErrUnknown) {
		t.Errorf("one that nobody knows: %v", err)
	}
}

// Once the second attempt has begun, a statement about the first one changes nothing. Whoever finds out its
// outcome gets to know it all the same.
func TestAStatementThatCameTooLateIsShown(t *testing.T) {
	made := open(t)
	first := made.lose("one")
	if reason := made.seen(first.ID).BlockReason; reason != "" {
		t.Errorf("nobody has said anything, and the reason is %s", reason)
	}
	made.repeat("one")
	said := stopped(first.Declared, guardian)
	if err := made.executions[0].Blocked(t.Context(), said); !errors.Is(err, execution.ErrFollowed) {
		t.Errorf("%v", err)
	}
	if found := made.seen(first.ID); found.State != execution.Unresolved || found.BlockReason != said.Reason {
		t.Errorf("%+v", found)
	}
}

func TestTheParametersOfWhatNobodyKnowsCanBeRead(t *testing.T) {
	made := open(t)
	lost := made.settle(made.send("lost"), execution.Unresolved, declaration.Timeout)
	done := made.settle(made.send("done"), execution.Done, "")
	kept, err := made.executions[1].Parameters(t.Context(), lost.ID)
	if err != nil || string(kept) != toBen {
		t.Errorf("%s, %v", kept, err)
	}
	if kept, err = made.executions[1].Parameters(t.Context(), done.ID); err != nil || kept != nil {
		t.Errorf("of a known outcome: %s, %v", kept, err)
	}
	if _, err = made.executions[1].Parameters(t.Context(), wire.NewID()); !errors.Is(err, declaration.ErrUnknown) {
		t.Errorf("of one that nobody knows: %v", err)
	}
}
