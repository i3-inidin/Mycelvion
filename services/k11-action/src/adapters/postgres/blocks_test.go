package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/installation"
)

// guardian is the one that the mails of these tests are sent to.
const guardian = "k20-smtp"

// Resolved implements postgres.Journal.
func (s *stage) Resolved(_ context.Context, _ pgx.Tx, resolved execution.Execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resolved = append(s.resolved, resolved)
	return s.broken
}

// stopped returns what a guardian says about a mail that it has stopped.
func stopped(declared declaration.Declaration, by string) execution.Block {
	return execution.Block{Token: declared.Token.ID, Guardian: by, Reason: "limit"}
}

// hear lets the second instance get the statement of the guardian.
func (s *stage) hear(declared declaration.Declaration, by string) {
	s.t.Helper()
	if err := s.executions[1].Blocked(s.t.Context(), stopped(declared, by)); err != nil {
		s.t.Fatal(err)
	}
}

// contradicts lets the second instance get a statement that contradicts what the tool has said.
func (s *stage) contradicts(begun execution.Execution) {
	s.t.Helper()
	err := s.executions[1].Blocked(s.t.Context(), stopped(begun.Declared, guardian))
	if !errors.Is(err, execution.ErrContradiction) {
		s.t.Errorf("%s: %v", begun.Key, err)
	}
}

// settle stores the outcome of an execution with its entries, and returns what is stored.
func (s *stage) settle(begun execution.Execution, state execution.State, reason string) execution.Execution {
	s.t.Helper()
	stored, err := s.executions[0].Settle(s.t.Context(), s.ended(begun, state, reason))
	if err != nil {
		s.t.Fatal(err)
	}
	if err := s.Prove(s.t.Context()); err != nil {
		s.t.Fatal(err)
	}
	return stored
}

// isStored compares the state of an execution and the end of its attempt with what a test expects.
func (s *stage) isStored(key string, state execution.State, reason string) execution.Execution {
	s.t.Helper()
	found := s.known(key)
	if found.State != state || found.Reason != reason {
		s.t.Errorf("%s is %s %q instead of %s %q", key, found.State, found.Reason, state, reason)
	}
	ended := s.count(`SELECT count(*) FROM attempt WHERE plan = $1 AND ending->>'result' = $2
  AND coalesce(ending->>'reason', '') = $3`, string(found.Declared.Attempt.Plan), string(state), reason)
	if ended != 1 {
		s.t.Errorf("the attempt of %s has not ended with %s", key, state)
	}
	return found
}

func TestAStatementWaitsForTheOutcome(t *testing.T) {
	made := open(t)
	declared := made.permit("one")
	made.hear(declared, guardian)
	begun := made.sending(declared, "one")
	if err := made.executions[0].Begin(t.Context(), begun); err != nil {
		t.Fatal(err)
	}
	if heard, err := made.executions[0].Heard(t.Context(), begun); !heard || err != nil {
		t.Errorf("heard %t, %v", heard, err)
	}
	stored := made.settle(begun, execution.Unresolved, declaration.Timeout)
	made.hear(declared, guardian)
	found := made.isStored("one", execution.Blocked, "")
	if stored.State != execution.Blocked || found.BlockReason != "limit" || found.Evidence != entry(11) {
		t.Errorf("stored %+v, found %+v", stored, found)
	}
	if len(made.settled) != 1 || made.settled[0].State != execution.Blocked || len(made.resolved) != 0 {
		t.Errorf("told of %+v and %+v", made.settled, made.resolved)
	}
}

// repeatable sends a mail over a tool that does the same request only once.
func (s *stage) repeatable(key string) execution.Execution {
	s.t.Helper()
	begun := s.sending(s.permit(key), key)
	begun.Guarantee = installation.Idempotent
	if err := s.executions[0].Begin(s.t.Context(), begun); err != nil {
		s.t.Fatal(err)
	}
	return begun
}

// again returns the declaration of the second attempt after an execution, which cites how the first has ended.
func (s *stage) again(key string) declaration.Declaration {
	s.t.Helper()
	first := s.known(key)
	wish := s.wish(first.Declared.Attempt.Plan, key+" again")
	wish.Attempt.Number, wish.StepToken, wish.RetryOf = 2, wire.NewID(), first.StepEvidence
	return wish
}

func TestAContradictionStaysUnresolved(t *testing.T) {
	made := open(t)
	begun := made.repeatable("one")
	made.hear(begun.Declared, guardian)
	made.settle(begun, execution.Done, "")
	// A person has to find out, so the same statement once more does not decide it, but says so again.
	made.contradicts(begun)
	made.isStored("one", execution.Unresolved, declaration.Internal)
	kept := made.count("SELECT count(*) FROM execution WHERE parameters IS NOT NULL")
	if kept != 1 || len(made.resolved) != 0 || !made.known("one").Contradicted {
		t.Errorf("%d parameters are kept, told of %+v", kept, made.resolved)
	}
	if _, err := made.instances[0].Begin(t.Context(), made.again("one")); !errors.Is(err, declaration.ErrStep) {
		t.Errorf("a second attempt before somebody has looked: %v", err)
	}
}

// unanswered sends a mail to which the tool has not answered in time. The entries about that are still missing.
func (s *stage) unanswered(key string) execution.Execution {
	s.t.Helper()
	begun := s.send(key)
	stored, err := s.executions[0].Settle(s.t.Context(), s.ended(begun, execution.Unresolved, declaration.Timeout))
	if err != nil || stored.State != execution.Unresolved {
		s.t.Fatalf("%s, %v", stored.State, err)
	}
	return begun
}

func TestALateStatementWaitsForTheEntries(t *testing.T) {
	made := open(t)
	begun := made.unanswered("one")
	early := made.executions[1].Blocked(t.Context(), stopped(begun.Declared, guardian))
	if early == nil || errors.Is(early, declaration.ErrUnknown) || errors.Is(early, execution.ErrFollowed) {
		t.Errorf("before the entries about the first outcome: %v", early)
	}
	if err := made.Prove(t.Context()); err != nil {
		t.Fatal(err)
	}
	down := errors.New("no journal")
	made.breaks(down)
	if err := made.executions[1].Blocked(t.Context(), stopped(begun.Declared, guardian)); !errors.Is(err, down) {
		t.Errorf("%v", err)
	}
	made.breaks(nil)
	made.isStored("one", execution.Unresolved, declaration.Timeout)
}

func TestALateStatementResolvesTheExecutionOnce(t *testing.T) {
	made := open(t)
	begun := made.unanswered("one")
	if err := made.Prove(t.Context()); err != nil {
		t.Fatal(err)
	}
	made.resolved = nil
	made.wait(time.Hour)
	made.hear(begun.Declared, "k20-web")
	made.isStored("one", execution.Unresolved, declaration.Timeout)
	for range 2 {
		made.hear(begun.Declared, guardian)
	}
	found := made.isStored("one", execution.Blocked, "")
	if none := (wire.EvidenceRef{}); found.Evidence != none || found.StepEvidence != none ||
		!found.Ended.Equal(made.now()) || found.BlockReason != "limit" || found.ResolvedBy != "guardian" {
		t.Errorf("%+v", found)
	}
	if kept := made.count("SELECT count(*) FROM execution WHERE parameters IS NOT NULL"); kept != 0 {
		t.Error("the parameters are still there")
	}
	if len(made.settled) != 1 || len(made.resolved) != 1 || made.resolved[0].State != execution.Blocked {
		t.Errorf("told of %+v and %+v", made.settled, made.resolved)
	}
}

func TestAKnownOutcomeStays(t *testing.T) {
	made := open(t)
	done, failed := made.send("done"), made.send("failed")
	made.settle(done, execution.Done, "")
	made.settle(failed, execution.Failed, declaration.TargetError)
	// The second time is for an instance that has kept the statement and stopped before it could say anything.
	for range 2 {
		made.contradicts(done)
		made.contradicts(failed)
	}
	if kept := made.count("SELECT count(*) FROM block"); kept != 2 {
		t.Errorf("%d of 2 statements are kept", kept)
	}
	made.isStored("done", execution.Done, "")
	made.isStored("failed", execution.Failed, declaration.TargetError)
	if len(made.resolved) != 0 {
		t.Errorf("told of %+v", made.resolved)
	}
}

func TestAStatementAboutAnUnknownTokenIsNotKept(t *testing.T) {
	made := open(t)
	made.send("one")
	err := made.executions[0].Blocked(t.Context(), stopped(declaration.Declaration{
		Token: declaration.Token{ID: wire.NewID()},
	}, guardian))
	if !errors.Is(err, declaration.ErrUnknown) || made.count("SELECT count(*) FROM block") != 0 {
		t.Errorf("%v", err)
	}
}

// The second attempt has begun because nobody knew the outcome of the first one. What that one was cannot
// change any more, but whoever looks at it finds the statement.
func TestTheSecondAttemptEndsTheWaitForAStatement(t *testing.T) {
	made := open(t)
	begun := made.repeatable("one")
	made.settle(begun, execution.Unresolved, declaration.Timeout)
	made.begin(made.again("one"))
	for range 2 {
		err := made.executions[1].Blocked(t.Context(), stopped(begun.Declared, guardian))
		if !errors.Is(err, execution.ErrFollowed) {
			t.Errorf("%v", err)
		}
	}
	made.isStored("one", execution.Unresolved, declaration.Timeout)
	if kept := made.count("SELECT count(*) FROM block WHERE reason = 'limit'"); kept != 1 {
		t.Errorf("%d statements are kept", kept)
	}
}

// Either the first attempt is blocked, or the second one begins, and never both.
func TestStatementAndSecondAttemptExcludeEachOther(t *testing.T) {
	made := open(t)
	for index := range 8 {
		key := fmt.Sprint(index)
		begun := made.repeatable(key)
		made.settle(begun, execution.Unresolved, declaration.Timeout)
		wish := made.again(key)
		var second, blocked error
		together(2, func(index int) {
			if index == 0 {
				_, second = made.instances[0].Begin(t.Context(), wish)
				return
			}
			blocked = made.executions[1].Blocked(t.Context(), stopped(begun.Declared, guardian))
		})
		switch state := made.known(key).State; {
		case second == nil && errors.Is(blocked, execution.ErrFollowed) && state == execution.Unresolved:
		case errors.Is(second, declaration.ErrStep) && blocked == nil && state == execution.Blocked:
		default:
			t.Errorf("the first attempt is %s after %v, the second one gets %v", state, blocked, second)
		}
	}
}

// The statement waits for the lock while the second attempt begins, and has to see it afterwards.
func TestAStatementSeesTheAttemptItHasWaitedFor(t *testing.T) {
	made, answer := open(t), make(chan error, 1)
	begun := made.repeatable("one")
	made.settle(begun, execution.Unresolved, declaration.Timeout)
	plan := string(begun.Declared.Attempt.Plan)
	err := made.database.Write(t.Context(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT FROM attempt WHERE plan = $1 FOR UPDATE", plan); err != nil {
			return err
		}
		go func() { answer <- made.executions[0].Blocked(t.Context(), stopped(begun.Declared, guardian)) }()
		for end := time.Now().Add(10 * time.Second); made.count(`SELECT count(*) FROM pg_stat_activity
WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				return errors.New("the statement does not wait")
			}
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO attempt (plan, step, number, token, expires)
SELECT plan, step, 2, $2::uuid, expires FROM attempt WHERE plan = $1`, plan, string(wire.NewID()))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-answer; !errors.Is(err, execution.ErrFollowed) {
		t.Errorf("%v", err)
	}
	made.isStored("one", execution.Unresolved, declaration.Timeout)
}

// Whichever comes first, outcome and statement find each other.
func TestStatementAndOutcomeMeet(t *testing.T) {
	made := open(t)
	for _, key := range []string{"one", "two", "three", "four", "five"} {
		begun := made.send(key)
		lost := made.ended(begun, execution.Unresolved, declaration.Timeout)
		together(2, func(index int) {
			if index == 0 {
				if _, err := made.executions[0].Settle(t.Context(), lost); err != nil {
					t.Error(err)
				}
				return
			}
			// Without the entries about the first outcome the event comes again.
			_ = made.executions[1].Blocked(t.Context(), stopped(begun.Declared, guardian))
		})
		if made.known(key).State == execution.Unresolved {
			if err := made.Prove(t.Context()); err != nil {
				t.Fatal(err)
			}
			made.hear(begun.Declared, guardian)
		}
		made.isStored(key, execution.Blocked, "")
	}
}
