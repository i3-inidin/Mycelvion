package postgres_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/rating"
)

func TestAnAnswerIsKeptAndAnnouncedOrNeither(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "One?")
	if !slices.Equal(stage.told.answers, []wire.ID{first.ID}) {
		t.Errorf("announced are %q", stage.told.answers)
	}
	stage.told.fault = errors.New("no event")
	dialogue, err := stage.Continue(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	turn := conversations.Turn{Run: wire.NewID(), Class: "internal", Answer: answer("Two?")}
	if err := dialogue.Keep(stage.ctx, turn, conversations.Notice{}); !errors.Is(err, stage.told.fault) {
		t.Errorf("an answer that cannot be announced gives %v", err)
	}
	if questions := stage.questions(anna, id); !slices.Equal(questions, []string{"One?"}) {
		t.Errorf("the conversation has %q", questions)
	}
}

func TestAnAnswerIsRatedByItsOwner(t *testing.T) {
	stage := open(t)
	dialogue, err := stage.take(anna, "")
	if err != nil {
		t.Fatal(err)
	}
	turn := conversations.Turn{
		Run: wire.NewID(), Class: "internal", Preferences: []wire.ID{wire.NewID()}, Answer: answer("One?"),
	}
	if err := dialogue.Keep(stage.ctx, turn, conversations.Notice{}); err != nil {
		t.Fatal(err)
	}
	want := rating.Rated{Run: turn.Run, Preferences: turn.Preferences}
	if rated, err := stage.Rated(stage.ctx, anna, turn.Answer.ID); err != nil || !reflect.DeepEqual(rated, want) {
		t.Errorf("the answer is %+v, %v", rated, err)
	}
	id := dialogue.Conversation().ID
	if _, turns, err := stage.Read(stage.ctx, anna, id); err != nil ||
		!slices.Equal(turns[0].Preferences, turn.Preferences) {
		t.Errorf("the conversation has %+v, %v", turns, err)
	}
	given := rating.Rating{Answer: turn.Answer.ID, Class: "wrong"}
	if err := stage.Announce(stage.ctx, given); err != nil ||
		!slices.Equal(stage.told.ratings, []rating.Rating{given}) {
		t.Errorf("announced are %+v, %v", stage.told.ratings, err)
	}
	for name, owner := range map[string]conversations.Owner{
		"somebody else": ben, "the person in another area": {Person: anna.Person, Area: "elsewhere"},
	} {
		if _, err := stage.Rated(stage.ctx, owner, turn.Answer.ID); !errors.Is(err, conversations.ErrUnknown) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := stage.Close(stage.ctx, anna, id); err != nil {
		t.Fatal(err)
	}
	if _, err := stage.Rated(stage.ctx, anna, turn.Answer.ID); !errors.Is(err, conversations.ErrUnknown) {
		t.Errorf("after the end of the conversation: %v", err)
	}
}
