// Second attempts at a tool that does the same request only once (K11 LLD 2.4 and 3.5). The first one may have
// acted, so what the second one did not do is no answer to what became of the step.

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// lose sends a mail whose outcome nobody knows, and that may be sent again.
func (s *stage) lose(key string) execution.Execution {
	s.t.Helper()
	return s.settle(s.repeatable(key), execution.Unresolved, declaration.Timeout)
}

// repeat begins the execution of the second attempt after lose.
func (s *stage) repeat(key string) execution.Execution {
	s.t.Helper()
	declared := s.allowed(s.begin(s.again(key)))
	s.end(declared, nil)
	begun := s.sending(s.find(declared.ID), key+" again")
	begun.Guarantee = installation.Idempotent
	if err := s.executions[0].Begin(s.t.Context(), begun); err != nil {
		s.t.Fatal(err)
	}
	return begun
}

// Another version of the tool may not know the key of the first attempt and would do the same once more.
func TestTheSecondAttemptIsForTheSameTool(t *testing.T) {
	made := open(t)
	made.lose("one")
	for name, change := range map[string]func(wish *declaration.Declaration){
		"another version": func(wish *declaration.Declaration) { wish.Tool = "mail-gateway@1.5.0" },
		"another action":  func(wish *declaration.Declaration) { wish.Action = "file.write" },
		"another content": func(wish *declaration.Declaration) { wish.Params = wire.SHA256(nil) },
	} {
		wish := made.again("one")
		change(&wish)
		if _, err := made.instances[0].Begin(t.Context(), wish); !errors.Is(err, declaration.ErrStep) {
			t.Errorf("%s: %v", name, err)
		}
	}
	made.repeat("one")
}

// secondEnds returns how many second attempts have ended with a result and a reason. Nothing may follow them.
func (s *stage) secondEnds(result execution.State, reason string) int {
	s.t.Helper()
	return s.count(`SELECT count(*) FROM attempt WHERE number = 2 AND ending->>'result' = $1
  AND coalesce(ending->>'reason', '') = $2 AND NOT ending ? 'repeatable'`, string(result), reason)
}

func TestTheStepHasNotFailedWhenTheFirstAttemptMayHaveActed(t *testing.T) {
	for name, each := range map[string]struct {
		state   execution.State
		reason  string
		wanted  execution.State
		doubted bool
	}{
		"done":            {execution.Done, "", execution.Done, false},
		"refused":         {execution.Failed, declaration.TargetError, execution.Unresolved, true},
		"not sent":        {execution.Failed, declaration.NotExecuted, execution.Unresolved, true},
		"lost once more":  {execution.Unresolved, declaration.Timeout, execution.Unresolved, false},
		"stopped halfway": {execution.Unresolved, declaration.Internal, execution.Unresolved, false},
	} {
		t.Run(name, func(t *testing.T) {
			made := open(t)
			made.lose("one")
			stored := made.settle(made.repeat("one"), each.state, each.reason)
			found := made.known("one again")
			if stored.State != each.wanted || found.State != each.wanted || found.Doubted != each.doubted {
				t.Errorf("stored %+v, found %+v", stored, found)
			}
			if made.secondEnds(each.wanted, each.reason) != 1 {
				t.Error("the second attempt has ended in another way")
			}
			if last := made.settled[len(made.settled)-1]; last.State != each.wanted || last.Counts() == each.doubted {
				t.Errorf("told of %+v", last)
			}
		})
	}
}

// As soon as the guardian of the first attempt has said that it sent nothing, the second one decides.
func TestTheStepHasFailedWhenTheFirstAttemptWasStopped(t *testing.T) {
	made := open(t)
	first := made.lose("one")
	begun := made.repeat("one")
	err := made.executions[1].Blocked(t.Context(), stopped(first.Declared, guardian))
	if !errors.Is(err, execution.ErrFollowed) {
		t.Errorf("%v", err)
	}
	if stored := made.settle(begun, execution.Failed, declaration.TargetError); stored.State != execution.Failed {
		t.Errorf("stored %+v", stored)
	}
}

// What a guardian says about the second attempt is kept, and the rules see it in the history of the run when it
// came in time. But it does not say what the first attempt did.
func TestABlockOfTheSecondAttemptDoesNotResolveTheStep(t *testing.T) {
	for _, early := range []bool{true, false} {
		made := open(t)
		made.lose("one")
		begun := made.repeat("one")
		if early {
			made.hear(begun.Declared, guardian)
		}
		stored := made.settle(begun, execution.Unresolved, declaration.Timeout)
		made.hear(begun.Declared, guardian)
		found := made.known("one again")
		if stored.State != execution.Unresolved || found.State != execution.Unresolved || len(made.resolved) != 0 ||
			found.Doubted != early || (found.BlockReason != "") != early {
			t.Errorf("early %t: stored %+v, found %+v", early, stored, found)
		}
		past, err := made.instances[0].Earlier(t.Context(), made.wish(wire.NewID(), "next"))
		if err != nil || (len(past) == 1) != early {
			t.Errorf("early %t: the rules see %+v, %v", early, past, err)
		}
	}
}

// A second attempt that nobody has used does not turn the step into one that has failed.
func TestAnUnusedSecondAttemptLeavesTheStepOpen(t *testing.T) {
	made := open(t)
	made.lose("one")
	made.begin(made.again("one"))
	made.wait(4 * time.Minute)
	made.expire()
	if made.secondEnds(execution.Unresolved, declaration.TokenExpired) != 1 || len(made.over) != 1 ||
		made.over[0].ended.Result != declaration.Unresolved {
		t.Errorf("told of %+v", made.over)
	}
}
