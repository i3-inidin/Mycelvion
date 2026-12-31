// Tests of the end of conversations in the database.

package postgres_test

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

func TestAClosedConversationIsGoneForItsPerson(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "Keep this?")
	dialogue, err := stage.Continue(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	ending, err := stage.Close(stage.ctx, anna, id)
	if err != nil || ending.Conversation != id || ending.Person != anna.Person || ending.Questions != 2 {
		t.Fatalf("the ending is %+v, %v", ending, err)
	}
	if _, err := stage.Close(stage.ctx, anna, id); !errors.Is(err, conversations.ErrUnknown) {
		t.Errorf("closing it twice gives %v", err)
	}
	turn := conversations.Turn{Run: wire.NewID(), Class: "internal", Answer: answer("Too late?")}
	if err := dialogue.Keep(stage.ctx, turn, conversations.Notice{}); !errors.Is(err, conversations.ErrUnknown) {
		t.Errorf("an answer that comes later gives %v", err)
	}
	if left := stage.count("SELECT count(*) FROM turn"); left != 1 {
		t.Errorf("%d answers are there, the content stays until it is destroyed", left)
	}
	if gone, err := stage.Destroy(stage.ctx, id); !gone || err != nil {
		t.Errorf("gone %v, %v", gone, err)
	}
	if left := stage.count("SELECT (SELECT count(*) FROM turn) + (SELECT count(*) FROM conversation)"); left != 0 {
		t.Errorf("%d rows are left", left)
	}
	if again, err := stage.Destroy(stage.ctx, id); again || err != nil {
		t.Errorf("destroying it twice: %v, %v", again, err)
	}
}

func TestWhatNobodyUsesIsClosed(t *testing.T) {
	stage := open(t)
	noon := time.Now().Truncate(time.Second)
	stage.Now = func() time.Time { return noon.AddDate(0, 0, -40) }
	old, _ := stage.ask(anna, "", "Old?")
	used, _ := stage.ask(anna, "", "Old, but used?")
	stage.Now = func() time.Time { return noon }
	stage.ask(anna, used, "Still used?")
	if closed, err := stage.CloseInactive(stage.ctx, noon.AddDate(0, 0, -30), 10); closed != 1 || err != nil {
		t.Errorf("closed %d, %v", closed, err)
	}
	ended, err := stage.Ended(stage.ctx, "", 10)
	if err != nil || len(ended) != 1 || ended[0].Conversation != old || ended[0].Reason != "retention" {
		t.Errorf("ended are %+v, %v", ended, err)
	}
	if after, err := stage.Ended(stage.ctx, old, 10); err != nil || len(after) != 0 {
		t.Errorf("after the last one there are %+v, %v", after, err)
	}
}

func TestTheStoreKnowsWhichEndingsAreInTheChain(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "Restored?")
	before, err := stage.Known(stage.ctx)
	if err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).Truncate(time.Second)
	stage.Now = func() time.Time { return later }
	ending, err := stage.Close(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := stage.Record(stage.ctx, id); err != nil {
		t.Fatal(err)
	}
	if known, err := stage.Known(stage.ctx); err != nil || !known.Equal(later) || !before.Before(known) {
		t.Errorf("known until %s, before %s, %v", known, before, err)
	}
	stage.execute("UPDATE conversation SET closed = NULL, reason = '', recorded = false")
	if found, err := stage.Repeat(stage.ctx, ending, false); !found || err != nil {
		t.Errorf("found %v, %v", found, err)
	}
	if again, err := stage.Repeat(stage.ctx, ending, false); again || err != nil {
		t.Errorf("found twice: %v, %v", again, err)
	}
	if ended, err := stage.Ended(stage.ctx, "", 5); err != nil || len(ended) != 1 || !ended[0].Recorded {
		t.Errorf("ended are %+v, %v", ended, err)
	}
}
