// Tests of who waits while an answer is locked, because what is held back has to be proven.

package postgres_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// busy checks that nothing is decided about an answer, because somebody else has it, and that nobody waits.
func (s *stage) busy(conversation, answer wire.ID) {
	s.t.Helper()
	begun := time.Now()
	err := s.Withhold(s.ctx, conversation, answer, func(answers.Answer, []wire.ID) ([]wire.ID, error) {
		s.t.Error("an answer is decided about that somebody else has")
		return nil, nil
	})
	if !errors.Is(err, deletions.ErrBusy) || time.Since(begun) > 5*time.Second {
		s.t.Errorf("after %s there is %v", time.Since(begun), err)
	}
}

// The others do not wait for the one that has the answer. Who comes later sees that it is done.
func TestOnlyOneInstanceHoldsSomethingBack(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	which := stage.quoting(first.ID)
	var instances sync.WaitGroup
	var proven atomic.Int32
	for range 4 {
		instances.Go(func() {
			err := stage.Withhold(stage.ctx, id, first.ID, func(_ answers.Answer, before []wire.ID) ([]wire.ID, error) {
				if len(before) == 0 {
					proven.Add(1)
				}
				return which.Sources, nil
			})
			if err != nil && !errors.Is(err, deletions.ErrBusy) {
				t.Error(err)
			}
		})
	}
	instances.Wait()
	if proven.Load() != 1 {
		t.Errorf("%d instances have held it back", proven.Load())
	}
	stage.withheld(deletions.Withheld{Answers: 1, Sources: 1})
}

// K13 does not answer while an answer is locked. Another instance leaves the answer alone, a person who reads or
// asks does not notice, and what deletes the conversation waits only until the call is over: no other answer of it
// is locked meanwhile.
func TestNobodyWaitsForTheEvidenceChainButADeletion(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	which := stage.quoting(first.ID)
	locked, over := make(chan struct{}), make(chan struct{})
	var others sync.WaitGroup
	others.Go(func() {
		err := stage.Withhold(stage.ctx, id, first.ID, func(answers.Answer, []wire.ID) ([]wire.ID, error) {
			close(locked)
			<-over
			return which.Sources, nil
		})
		if err != nil {
			t.Error(err)
		}
	})
	<-locked
	stage.busy(id, first.ID)
	if got := stage.questions(anna, id); len(got) != 1 {
		t.Errorf("the person reads %v", got)
	}
	_, second := stage.ask(anna, id, "Two?")
	if _, err := stage.Close(stage.ctx, anna, id); err != nil {
		t.Errorf("the conversation cannot be closed: %v", err)
	}
	var destroyed atomic.Bool
	others.Go(func() {
		done, err := stage.Destroy(stage.ctx, id)
		if err != nil || !done {
			t.Errorf("destroyed is %t, %v", done, err)
		}
		destroyed.Store(true)
	})
	time.Sleep(200 * time.Millisecond)
	if destroyed.Load() {
		t.Error("the conversation goes although an answer of it is locked")
	}
	stage.busy(id, second.ID)
	close(over)
	others.Wait()
	stage.withheld(deletions.Withheld{})
}

// An erasure has begun, so nothing of it is held back any more, and it does not wait for one answer after the
// other.
func TestADeletionGoesFirst(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	err := stage.database.Write(stage.ctx, func(tx pgx.Tx) error {
		if _, err := stage.Erase(stage.ctx, tx, anna.Person, 5); err != nil {
			return err
		}
		stage.busy(id, first.ID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = stage.Withhold(stage.ctx, id, first.ID, nil)
	if err != nil {
		t.Errorf("an answer that is gone gives %v", err)
	}
}
