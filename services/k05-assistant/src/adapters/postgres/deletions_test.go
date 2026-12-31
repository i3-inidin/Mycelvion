// Tests of what the database knows about deletions of K09.

package postgres_test

import (
	"errors"
	"reflect"
	"slices"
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

// lost returns losses for one reason.
func lost(reason deletions.Reason, sources ...wire.ID) (gone []deletions.Loss) {
	for _, each := range sources {
		gone = append(gone, deletions.Loss{Source: each, Reason: reason})
	}
	return gone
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
	all := lost(deletions.SourceDeleted, append(gone, wire.NewID(), gone[0])...)
	if err := stage.Learn(stage.ctx, all, 12); err != nil {
		t.Fatal(err)
	}
	if reached, err := stage.Reached(stage.ctx); reached != 12 || err != nil {
		t.Errorf("reached is %d, %v", reached, err)
	}
	found := stage.cites("", 5, 2)
	if found[0].Conversation != id || len(found[0].Gone) != 1 || !slices.Contains(all, found[0].Gone[0]) {
		t.Errorf("cited in %+v", found)
	}
	if next := stage.cites(found[0].Answer, 1, 1); !reflect.DeepEqual(next, found[1:]) {
		t.Errorf("after the first one there is %+v", next)
	}
}

func TestWhatAnswersCiteIsListedPageByPage(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	_, second := stage.ask(anna, id, "Two?")
	_, third := stage.ask(ben, "", "Three?")
	stage.execute("UPDATE turn SET originals = originals || originals WHERE answer = $1", string(first.ID))
	stage.execute("UPDATE turn SET originals = '{}' WHERE answer = $1", string(second.ID))
	want := [][]wire.ID{first.Originals(), third.Originals()}
	if first.ID > third.ID {
		slices.Reverse(want)
	}
	var found [][]wire.ID
	for after := wire.ID(""); ; {
		cited, last, err := stage.Cited(stage.ctx, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		if after = last; last == "" {
			break
		}
		found = append(found, cited)
	}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("cited are %v, not %v", found, want)
	}
}

func TestAnAnswerIsChangedWhereItIs(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	stage.ask(anna, id, "Two?")
	if err := stage.Note(stage.ctx, lost(deletions.StatementEnded, first.Originals()...)...); err != nil {
		t.Fatal(err)
	}
	which := stage.cites("", 5, 1)[0]
	if err := stage.Change(stage.ctx, which, without(which.Gone[0].Source)); err != nil {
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
	statement := lost(deletions.StatementEnded, answer.Originals()...)
	begun := time.Now()
	stage.Now = func() time.Time { return begun.Add(-time.Hour) }
	if err := stage.Note(stage.ctx, statement...); err != nil {
		t.Fatal(err)
	}
	// Somebody says so again, so the time counts anew; the first reason stays.
	stage.Now = time.Now
	again := lost(deletions.SourceDeleted, answer.Originals()...)
	if err := errors.Join(stage.Note(stage.ctx, again...), stage.Forget(stage.ctx, begun)); err != nil {
		t.Fatal(err)
	}
	which := stage.cites("", 5, 1)[0]
	if !slices.Equal(which.Gone, statement) {
		t.Errorf("gone is %+v", which.Gone)
	}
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
