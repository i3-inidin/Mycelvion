package postgres_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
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
