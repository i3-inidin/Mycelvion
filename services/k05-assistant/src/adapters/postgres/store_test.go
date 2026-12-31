// Tests of what a conversation keeps, for whom, and how.

package postgres_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
)

func TestAConversationKeepsQuestionsAndAnswersSealed(t *testing.T) {
	stage := open(t)
	id, first := stage.ask(anna, "", "Which way do we travel to Tartu?")
	stage.ask(anna, id, "And back?")
	found, turns, err := stage.Read(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	if found.Title != "Which way do we travel to Tartu?" || found.Channel != "web" || found.Questions != 2 ||
		!slices.Equal(found.Classes, []string{"internal"}) {
		t.Errorf("the conversation is %+v", found)
	}
	if !slices.Equal(asked(turns), []string{"Which way do we travel to Tartu?", "And back?"}) {
		t.Errorf("the turns are %+v", turns)
	}
	kept, given := turns[0].Answer, first.Claims[0].Citations[0]
	citation := kept.Claims[0].Citations[0]
	if citation.Quote != "" || citation.Passage != given.Passage || citation.Title != given.Title {
		t.Errorf("the citation is %+v", citation)
	}
	if kept.Evidence != first.Evidence || kept.Asked != first.Asked || kept.Outcome != first.Outcome {
		t.Errorf("the answer is %+v, given was %+v", kept, first)
	}
	if first.Claims[0].Citations[0].Quote == "" {
		t.Error("keeping an answer has changed it for the person who waits for it")
	}
}

func TestTheDatabaseKnowsWhatIsCitedButNotWhatIsSaid(t *testing.T) {
	stage := open(t)
	id, given := stage.ask(anna, "", "Which way do we travel to Tartu?")
	stage.ask(anna, id, "And back?")
	if stage.readable("Tartu", "Trains", "train", "Travel policy", "And back") {
		t.Error("the database can read what was asked and answered")
	}
	original := given.Claims[0].Citations[0].Original
	cited := "SELECT count(*) FROM turn WHERE originals @> ARRAY[$1::uuid]"
	if count := stage.count(cited, string(original)); count != 1 {
		t.Errorf("%d answers cite the original", count)
	}
}

func TestOnlyTheOwnerFindsAConversation(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "Who is on call?")
	elsewhere := conversations.Owner{Person: anna.Person, Area: "subsidiary"}
	for _, other := range []conversations.Owner{ben, elsewhere} {
		if _, _, err := stage.Read(stage.ctx, other, id); !errors.Is(err, conversations.ErrUnknown) {
			t.Errorf("%v reads: %v", other, err)
		}
		if _, err := stage.Continue(stage.ctx, other, id); !errors.Is(err, conversations.ErrUnknown) {
			t.Errorf("%v continues: %v", other, err)
		}
		if _, err := stage.Close(stage.ctx, other, id); !errors.Is(err, conversations.ErrUnknown) {
			t.Errorf("%v deletes: %v", other, err)
		}
		if found, err := stage.List(stage.ctx, other, "", 10); err != nil || len(found) != 0 {
			t.Errorf("%v sees %v, %v", other, found, err)
		}
	}
	if questions := stage.questions(anna, id); len(questions) != 1 {
		t.Errorf("the conversation has %q", questions)
	}
}

func TestAConversationTakesSoManyQuestions(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "One?")
	stage.ask(anna, id, "Two?")
	stage.ask(anna, id, "Three?")
	if _, err := stage.Continue(stage.ctx, anna, id); !errors.Is(err, conversations.ErrFull) {
		t.Errorf("a fourth question gives %v", err)
	}
	if questions := stage.questions(anna, id); !slices.Equal(questions, []string{"One?", "Two?", "Three?"}) {
		t.Errorf("the conversation has %q", questions)
	}
}

func TestQuestionsAtTheSameTimeKeepTheirOrder(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "One?")
	second, err := stage.Continue(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	third, err := stage.Continue(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for question, dialogue := range map[string]conversations.Dialogue{"Two?": second, "Three?": third} {
		group.Go(func() {
			turn := conversations.Turn{Run: wire.NewID(), Class: "public", Answer: answer(question)}
			if err := dialogue.Keep(stage.ctx, turn, conversations.Notice{}); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if questions := stage.questions(anna, id); !slices.Equal(questions, []string{"One?", "Two?", "Three?"}) {
		t.Errorf("the conversation has %q", questions)
	}
	found, _, err := stage.Read(stage.ctx, anna, id)
	if err != nil || !slices.Equal(found.Classes, []string{"internal", "public"}) {
		t.Errorf("the classes are %q, %v", found.Classes, err)
	}
}

func TestAQuestionSeesTheLastTurns(t *testing.T) {
	stage := open(t)
	stage.Store = postgres.New(stage.database, stage.keys(), &stage.told, 20)
	id, _ := stage.ask(anna, "", "1?")
	for _, question := range []string{"2?", "3?", "4?", "5?", "6?", "7?", "8?"} {
		stage.ask(anna, id, question)
	}
	dialogue, err := stage.Continue(stage.ctx, anna, id)
	if err != nil {
		t.Fatal(err)
	}
	if earlier := asked(dialogue.Earlier()); !slices.Equal(earlier, []string{"3?", "4?", "5?", "6?", "7?", "8?"}) {
		t.Errorf("the question sees %q", earlier)
	}
	if number := dialogue.Conversation().Questions; number != 9 {
		t.Errorf("it is question %d", number)
	}
}

func TestTheListHasPages(t *testing.T) {
	stage := open(t)
	var ids []wire.ID
	for _, question := range []string{"First?", "Second?", "Third?"} {
		id, _ := stage.ask(anna, "", question)
		ids = append(ids, id)
	}
	empty, err := stage.Start(stage.ctx, anna, "", "")
	if err != nil {
		t.Fatal(err)
	}
	stage.ask(ben, "", "Somebody else's?")
	page, err := stage.List(stage.ctx, anna, "", 2)
	if err != nil || len(page) != 2 || page[0].ID != empty.ID || page[0].Title != "" || page[1].Title != "Third?" {
		t.Fatalf("the first page is %+v, %v", page, err)
	}
	page, err = stage.List(stage.ctx, anna, page[1].ID, 5)
	if err != nil || len(page) != 2 || page[0].Title != "Second?" || page[1].ID != ids[0] {
		t.Errorf("the second page is %+v, %v", page, err)
	}
}

func TestAKeyThatWasHeldTooLongIsOpenedAgain(t *testing.T) {
	stage := open(t)
	dialogue, err := stage.Begin(stage.ctx, anna, "web", "en")
	if err != nil {
		t.Fatal(err)
	}
	postgres.Spend(dialogue)
	turn := conversations.Turn{Run: wire.NewID(), Class: "internal", Answer: answer("Did it take long?")}
	if err := dialogue.Keep(stage.ctx, turn, conversations.Notice{}); err != nil {
		t.Fatal(err)
	}
	if questions := stage.questions(anna, dialogue.Conversation().ID); len(questions) != 1 {
		t.Errorf("the conversation has %q", questions)
	}
	if opened := stage.vault.Used("unwrap k05.data"); opened != 2 {
		t.Errorf("the key was opened %d times", opened)
	}
}

func TestSealedContentBelongsToItsPlace(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "Mine?")
	other, _ := stage.ask(ben, "", "Yours?")
	stage.ask(anna, id, "Mine too?")
	stage.execute(`UPDATE turn SET content = (SELECT content FROM turn WHERE conversation = $1 AND number = 2)
WHERE conversation = $1 AND number = 1`, string(id))
	if _, _, err := stage.Read(stage.ctx, anna, id); !errors.Is(err, keys.ErrSealed) {
		t.Errorf("an answer in the place of another one gives %v", err)
	}
	stage.execute(`UPDATE conversation SET key = own.key, wrapped = own.wrapped, title = own.title
FROM conversation AS own WHERE conversation.id = $1 AND own.id = $2`, string(other), string(id))
	if _, err := stage.List(stage.ctx, ben, "", 5); err == nil {
		t.Error("a title with the key of another conversation can be read")
	}
}

func TestWithoutK18NothingCanBeReadOrAsked(t *testing.T) {
	stage := open(t)
	id, _ := stage.ask(anna, "", "Is it open?")
	stage.vault.Fail("halted.provider")
	_, _, reading := stage.Read(stage.ctx, anna, id)
	_, continuing := stage.Continue(stage.ctx, anna, id)
	_, beginning := stage.Begin(stage.ctx, anna, "", "")
	_, listing := stage.List(stage.ctx, anna, "", 5)
	for name, err := range map[string]error{
		"reading": reading, "continuing": continuing, "beginning": beginning, "listing": listing,
	} {
		if found, known := problem.As(err); !known || found.Class != problem.Halted {
			t.Errorf("%s gives %v", name, err)
		}
	}
}
