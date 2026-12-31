// Tests of what is held back in the database, and of who gets it all the same.

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// quoting returns the kept answer with an ID, and everything that it cites.
func (s *stage) quoting(answer wire.ID) deletions.Quoting {
	s.t.Helper()
	found, err := s.Cited(s.ctx, "", 10)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, each := range found {
		if each.Answer == answer {
			return each
		}
	}
	s.t.Fatalf("answer %s is not among %+v", answer, found)
	return deletions.Quoting{}
}

// withholds holds back what rests on some sources of an answer. The decision is made with the whole answer.
func (s *stage) withholds(which deletions.Quoting, sources ...wire.ID) {
	s.t.Helper()
	decided := 0
	decide := func(whole answers.Answer, _ []wire.ID) ([]wire.ID, error) {
		decided++
		if len(whole.Claims) != 1 {
			s.t.Errorf("the decision is about %+v", whole)
		}
		return sources, nil
	}
	err := s.Withhold(s.ctx, which.Conversation, which.Answer, decide)
	if err != nil || decided != 1 {
		s.t.Fatalf("decided %d times, %v", decided, err)
	}
}

// turns returns what a person gets of a conversation.
func (s *stage) turns(id wire.ID) []conversations.Turn {
	s.t.Helper()
	_, turns, err := s.Read(s.ctx, anna, id)
	if err != nil {
		s.t.Fatal(err)
	}
	return turns
}

// withheld checks how much is held back.
func (s *stage) withheld(want deletions.Withheld) {
	s.t.Helper()
	if found, err := s.Withheld(s.ctx); err != nil || found != want {
		s.t.Errorf("held back is %+v, not %+v, %v", found, want, err)
	}
}

func TestWhatIsHeldBackLeavesOnlyWithADataRequest(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	stage.ask(anna, id, "Two?")
	before, which := stage.turns(id), stage.quoting(first.ID)
	stage.withheld(deletions.Withheld{})
	stage.withholds(which, which.Sources...)
	stage.withheld(deletions.Withheld{Answers: 1, Sources: 1})
	if again := stage.quoting(first.ID); !reflect.DeepEqual(again.Withheld, which.Sources) {
		t.Errorf("noted is %+v", again)
	}
	dialogue, err := stage.take(anna, id)
	if err != nil {
		t.Fatal(err)
	}
	for name, turns := range map[string][]conversations.Turn{
		"the person gets": stage.turns(id), "the next question sees": dialogue.Earlier(),
	} {
		one, two := turns[0].Answer, turns[1].Answer
		if len(one.Claims) != 0 || one.WithheldClaims != 1 || one.RemovedClaims != 0 || one.Status != "" {
			t.Errorf("%s %+v", name, one)
		}
		if len(two.Claims) != 1 || two.WithheldClaims != 0 {
			t.Errorf("%s of the other answer %+v", name, two)
		}
	}
	export, err := stage.Next(stage.ctx, "", func(context.Context, pgx.Tx) (wire.Pseudonym, error) {
		return anna.Person, nil
	})
	if err != nil || len(export.Turns) != 2 {
		t.Fatalf("handed over is %+v, %v", export, err)
	}
	if whole := export.Turns[0].Answer; len(whole.Claims) != 1 || whole.WithheldClaims != 1 {
		t.Errorf("the person of a request gets %+v", whole)
	}
	stage.withholds(which)
	stage.withheld(deletions.Withheld{})
	if after := stage.turns(id); !reflect.DeepEqual(after, before) {
		t.Errorf("then there is %+v, not %+v", after, before)
	}
}

func TestWithoutItsProofNothingIsHeldBack(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	which, down := stage.quoting(first.ID), errors.New("down")
	hold := func(decide deletions.Decision) error {
		return stage.Withhold(stage.ctx, which.Conversation, which.Answer, decide)
	}
	err := hold(func(answers.Answer, []wire.ID) ([]wire.ID, error) { return which.Sources, down })
	if !errors.Is(err, down) {
		t.Errorf("without a proof there is %v", err)
	}
	stage.withheld(deletions.Withheld{})
	if _, err := stage.Destroy(stage.ctx, id); err != nil {
		t.Fatal(err)
	}
	err = hold(func(answers.Answer, []wire.ID) ([]wire.ID, error) {
		t.Error("an answer that is gone is held back")
		return nil, nil
	})
	if err != nil {
		t.Errorf("an answer that is gone gives %v", err)
	}
}

func TestWhatIsRemovedIsNotHeldBackAnyMore(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	which := stage.quoting(first.ID)
	stage.withholds(which, which.Sources...)
	if err := stage.Note(stage.ctx, lost(deletions.SourceDeleted, which.Sources...)...); err != nil {
		t.Fatal(err)
	}
	if err := stage.Change(stage.ctx, stage.cites("", 5, 1)[0], without(which.Sources[0])); err != nil {
		t.Fatal(err)
	}
	stage.withheld(deletions.Withheld{})
	if left := stage.turns(id)[0].Answer; left.RemovedClaims != 1 || left.WithheldClaims != 0 {
		t.Errorf("left is %+v", left)
	}
}

// Between the entry in the evidence chain and its effect the cleaner cannot change the answer. It does so later,
// and then nothing is held back any more.
func TestNobodyChangesAnAnswerWhileItIsDecidedAbout(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	which := stage.quoting(first.ID)
	if err := stage.Note(stage.ctx, lost(deletions.SourceDeleted, which.Sources...)...); err != nil {
		t.Fatal(err)
	}
	citing := stage.cites("", 5, 1)[0]
	var cleaner sync.WaitGroup
	err := stage.Withhold(stage.ctx, id, first.ID, func(answers.Answer, []wire.ID) ([]wire.ID, error) {
		taken := stage.database.Write(stage.ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(stage.ctx, "SELECT FROM turn WHERE answer = $1 FOR UPDATE NOWAIT", string(first.ID))
			return err
		})
		if taken == nil {
			t.Error("somebody else can change the answer")
		}
		cleaner.Go(func() {
			if err := stage.Change(stage.ctx, citing, without(which.Sources[0])); err != nil {
				t.Error(err)
			}
		})
		return which.Sources, nil
	})
	cleaner.Wait()
	if err != nil {
		t.Fatal(err)
	}
	stage.withheld(deletions.Withheld{})
	left := stage.turns(id)[0].Answer
	if left.RemovedClaims != 1 || left.WithheldClaims != 0 || len(left.Claims) != 0 {
		t.Errorf("left is %+v", left)
	}
}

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
			if err != nil {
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

// An instance of an older version takes a claim out and does not know that it was held back.
func TestWhatIsNotCitedDoesNotCountAsHeldBack(t *testing.T) {
	stage := open(t)
	_, first := stage.ask(anna, "", "One?")
	which := stage.quoting(first.ID)
	stage.withholds(which, which.Sources...)
	stage.execute("UPDATE turn SET originals = '{}' WHERE answer = $1", string(first.ID))
	stage.withheld(deletions.Withheld{})
}

// K13 does not answer while an answer is locked. The person does not notice, and what deletes the conversation
// waits only until the call is over: no other answer of it is locked meanwhile.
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
	if got := stage.questions(anna, id); len(got) != 1 {
		t.Errorf("the person reads %v", got)
	}
	_, second := stage.ask(anna, id, "Two?")
	if _, err := stage.Close(stage.ctx, anna, id); err != nil {
		t.Errorf("the person cannot close the conversation: %v", err)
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
	err := stage.Withhold(stage.ctx, id, second.ID, func(answers.Answer, []wire.ID) ([]wire.ID, error) {
		t.Error("another answer is locked while the conversation is being deleted")
		return nil, nil
	})
	if err == nil {
		t.Error("nobody says that the other answer was left alone")
	}
	close(over)
	others.Wait()
	stage.withheld(deletions.Withheld{})
}

// An erasure has begun, so nothing of it is held back any more, and it does not wait for one answer after the
// other.
func TestADeletionGoesFirst(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	hold := func() error {
		return stage.Withhold(stage.ctx, id, first.ID, func(answers.Answer, []wire.ID) ([]wire.ID, error) {
			t.Error("an answer is decided about that goes")
			return nil, nil
		})
	}
	err := stage.database.Write(stage.ctx, func(tx pgx.Tx) error {
		if _, err := stage.Erase(stage.ctx, tx, anna.Person, 5); err != nil {
			return err
		}
		if err := hold(); err == nil {
			t.Error("nobody says that it was not done")
		}
		return nil
	})
	if err := errors.Join(err, hold()); err != nil {
		t.Error(err)
	}
}
