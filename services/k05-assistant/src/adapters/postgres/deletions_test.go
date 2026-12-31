// Tests of what the database knows about deletions of K09.

package postgres_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/deletions"
)

// without takes out what rests on an original.
func without(original wire.ID) func(answers.Answer) (answers.Answer, error) {
	return func(before answers.Answer) (answers.Answer, error) {
		after, _ := before.Without(original)
		return after, nil
	}
}

// cites returns a number of answers that cite something that is gone, those after one.
func (s *stage) cites(after wire.ID, most, want int) []deletions.Citing {
	s.t.Helper()
	found, err := s.Citing(s.ctx, after, most)
	if err != nil || len(found) != want {
		s.t.Fatalf("cited in %+v, %v", found, err)
	}
	return found
}

func TestAnAnswerThatCitesWhatIsGoneIsFound(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	_, second := stage.ask(anna, id, "Two?")
	stage.ask(anna, id, "Three?")
	gone := []wire.ID{first.Originals()[0], second.Originals()[0]}
	if err := stage.Learn(stage.ctx, append(gone, wire.NewID(), gone[0]), 12); err != nil {
		t.Fatal(err)
	}
	if reached, err := stage.Reached(stage.ctx); reached != 12 || err != nil {
		t.Errorf("reached is %d, %v", reached, err)
	}
	found := stage.cites("", 5, 2)
	if found[0].Conversation != id || len(found[0].Gone) != 1 {
		t.Errorf("cited in %+v", found)
	}
	if next := stage.cites(found[0].Answer, 1, 1); !reflect.DeepEqual(next, found[1:]) {
		t.Errorf("after the first one there is %+v", next)
	}
}

func TestAnAnswerIsChangedWhereItIs(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	stage.ask(anna, id, "Two?")
	if err := stage.Note(stage.ctx, first.Originals()[0]); err != nil {
		t.Fatal(err)
	}
	which := stage.cites("", 5, 1)[0]
	if err := stage.Change(stage.ctx, which, without(which.Gone[0])); err != nil {
		t.Fatal(err)
	}
	stage.cites("", 5, 0)
	_, turns, err := stage.Read(stage.ctx, anna, id)
	if err != nil || len(turns) != 2 {
		t.Fatalf("the conversation has %d turns, %v", len(turns), err)
	}
	for index, removed := range []int{1, 0} {
		if left := turns[index].Answer; left.RemovedClaims != removed || len(left.Claims) != 1-removed {
			t.Errorf("answer %d is %+v", index, left)
		}
	}
}

func TestWhatIsGoneIsForgottenInTheEnd(t *testing.T) {
	stage := open(t)
	id, answer := stage.ask(anna, "", "One?")
	statement := answer.Originals()[0]
	begun := time.Now()
	stage.Now = func() time.Time { return begun.Add(-time.Hour) }
	if err := stage.Note(stage.ctx, statement); err != nil {
		t.Fatal(err)
	}
	// It is deleted again, so the time counts anew.
	stage.Now = time.Now
	if err := errors.Join(stage.Note(stage.ctx, statement), stage.Forget(stage.ctx, begun)); err != nil {
		t.Fatal(err)
	}
	which := stage.cites("", 5, 1)[0]
	if err := stage.Forget(stage.ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	stage.cites("", 5, 0)
	if _, err := stage.Destroy(stage.ctx, id); err != nil {
		t.Fatal(err)
	}
	err := stage.Change(stage.ctx, which, func(answers.Answer) (answers.Answer, error) {
		t.Error("an answer that is gone is changed")
		return answers.Answer{}, nil
	})
	if err != nil {
		t.Errorf("an answer that is gone gives %v", err)
	}
}
