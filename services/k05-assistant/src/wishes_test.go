// Tests of what a person tells the assistant to remember (K05 LLD 4).

package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// wishful is a question with something to remember.
const wishful = "How do I travel? And from now on be brief."

// wishing lets the model find what is to be remembered in wishful. Without a query it finds no question there.
func (s *stage) wishing(queries ...string) {
	s.models.Set(standin.Plan, func(standin.Order) standin.Reply {
		return standin.JSON(map[string]any{
			"question": question, "queries": append([]string{}, queries...), "task": "answer",
			"data_class": "internal", "earlier_sources": false, "remember": []string{"be brief"},
		})
	})
}

func TestAWishCountsFromNowOn(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.wishing("travel")
	answer, id := stage.ask("", wishful)
	came := standin.Instruction{
		Subject: anna, Purpose: "personal-memory", Key: string(answer.ID) + ".0", Text: "be brief",
		Level: "user_general",
	}
	if got := stage.memory.Instructions(); !slices.Equal(got, []standin.Instruction{came}) {
		t.Fatalf("K12 gets %+v, not %+v", got, came)
	}
	want := []answers.Remembered{{
		Text: "be brief", State: answers.Stored, Entry: stage.memory.Entries(anna)[0].ID,
	}}
	if answer.Outcome != answers.Answered || answer.Memory != answers.None || !slices.Equal(answer.Remembered, want) {
		t.Errorf("the answer is %+v", answer)
	}
	stage.sameAsKept(id, answer)
	// The next question finds it in the memory, so nothing is stored twice.
	answer, _ = stage.ask(id, wishful)
	if answer.Memory != answers.Applied || !slices.Equal(answer.Remembered, want) ||
		len(stage.memory.Instructions()) != 1 {
		t.Errorf("the second time the answer is %+v", answer)
	}
}

func TestAMessageWithoutAQuestion(t *testing.T) {
	stage := start(t)
	stage.wishing()
	answer, _ := stage.ask("", wishful)
	if answer.Outcome != answers.Abstained || answer.Abstention != answers.NoQuestion ||
		len(answer.Remembered) != 1 || answer.Remembered[0].State != answers.Stored {
		t.Errorf("the answer is %+v", answer)
	}
	if entry := stage.fields("f.answer"); entry["abstention"] != "no_question" {
		t.Errorf("f.answer has %v", entry)
	}
	if searches := stage.knowledge.Searches(); len(searches) != 0 {
		t.Errorf("K09 was asked %+v", searches)
	}
	if got := stage.record(0).Parts; !reflect.DeepEqual(got, []standin.Part{ended("abstained.no_question")}) {
		t.Errorf("K12 gets %+v", got)
	}
}

// Nobody has to do without an answer because K12 does not store something, and nobody believes that it did.
func TestAnAnswerSaysWhatK12DoesNotStore(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.wishing("travel")
	id := stage.begin(anna)
	for _, entry := range stage.memory.Errors.Entries() {
		stage.memory.Fail(entry.Code)
		want := answers.Remembered{Text: "be brief", State: answers.Failed}
		if entry.Code == "conflict.full" {
			want.State = answers.Full
		}
		answer, _ := stage.ask(id, wishful)
		if answer.Outcome != answers.Answered || !slices.Equal(answer.Remembered, []answers.Remembered{want}) {
			t.Errorf("%s: the answer is %+v", entry.Code, answer)
		}
	}
	stage.Collector.Await(t, "k05", "mycelvion.k05.instructions.handled", "k12.halted.keys",
		"K12 has not stored what a person wants to be remembered")
}

// Behind some channels there can be a program that writes for its person.
func TestAProgramStoresNothingForItsPerson(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.wishing("travel")
	between := &callctx.Actor{Subject: "s-k01-mcp"}
	for _, each := range []struct {
		channel string
		actor   *callctx.Actor
	}{{"mcp", nil}, {"rest", nil}, {"web", between}} {
		var answer answers.Answer
		input := client.Input{Body: map[string]string{"question": wishful, "channel": each.channel}}
		calls := stage.as(callctx.Token{Subject: anna, Actor: each.actor})
		if _, code := stage.send(calls, "askNew", input, &answer); code != "" {
			t.Fatalf("%s: the question gets %q", each.channel, code)
		}
		want := answers.Remembered{Text: "be brief", State: answers.NotHere}
		if answer.Outcome != answers.Answered || !slices.Equal(answer.Remembered, []answers.Remembered{want}) {
			t.Errorf("%s: the answer is %+v", each.channel, answer)
		}
	}
	if got := stage.memory.Instructions(); len(got) != 0 {
		t.Errorf("K12 gets %+v", got)
	}
}
