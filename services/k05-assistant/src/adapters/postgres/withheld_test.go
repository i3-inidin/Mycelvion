// Tests of what is held back in the database, and of who gets it all the same.

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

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

// withholds holds back what rests on some sources of an answer. Its proof gets the whole answer.
func (s *stage) withholds(which deletions.Quoting, sources ...wire.ID) {
	s.t.Helper()
	proven := 0
	err := s.Withhold(s.ctx, which, sources, func(whole answers.Answer) error {
		proven++
		if len(whole.Claims) != 1 {
			s.t.Errorf("the proof is about %+v", whole)
		}
		return nil
	})
	if err != nil || proven != 1 {
		s.t.Fatalf("proven %d times, %v", proven, err)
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
	err := stage.Withhold(stage.ctx, which, which.Sources, func(answers.Answer) error { return down })
	if !errors.Is(err, down) {
		t.Errorf("without a proof there is %v", err)
	}
	stage.withheld(deletions.Withheld{})
	if _, err := stage.Destroy(stage.ctx, id); err != nil {
		t.Fatal(err)
	}
	err = stage.Withhold(stage.ctx, which, which.Sources, func(answers.Answer) error {
		t.Error("an answer that is gone is held back")
		return nil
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
