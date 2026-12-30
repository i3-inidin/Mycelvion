// Tests of what a person has told the platform, and of what they think of an answer (K05 LLD 4).

package main

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// Only the one who writes gets to know the preferences, and only those about the form of all answers.
func TestAnAnswerFollowsThePreferencesOfItsPerson(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	wish, team, fact := standin.Preference("Be brief."), standin.Preference("Use tables."), standin.Preference("I fly.")
	team.Level, fact.Kind = "team", "fact"
	stage.memory.Remember(anna, team, wish, fact)
	stage.memory.Remember(ben, standin.Preference("Write in verse."))
	answer, id := stage.ask("", question)
	if answer.Outcome != answers.Answered || answer.Memory != answers.Applied {
		t.Errorf("the answer is %+v", answer)
	}
	if used := stage.fields("f.answer")["memory"]; !reflect.DeepEqual(used, []any{string(wish.ID)}) {
		t.Errorf("the chain has %v", used)
	}
	want := standin.Recall{Subject: anna, Purpose: "personal-memory", Task: "answer", Levels: []string{"user_general"}}
	if recalls := stage.memory.Recalls(); !reflect.DeepEqual(recalls, []standin.Recall{want}) {
		t.Errorf("K12 was asked %+v", recalls)
	}
	var document struct {
		Preferences []string `json:"preferences"`
	}
	draft := stage.models.Orders(standin.Draft)[0]
	draft.Document(t, &document)
	if !slices.Equal(document.Preferences, []string{"Be brief."}) || draft.Class != "confidential" ||
		strings.Contains(draft.Instruction, "brief.") {
		t.Errorf("the one who writes gets %+v", draft)
	}
	for _, kind := range []standin.Kind{standin.Plan, standin.Judgement} {
		if order := stage.models.Orders(kind)[0]; strings.Contains(order.Request, "brief") {
			t.Errorf("the %s gets the preferences too", kind)
		}
	}
	stage.memory.Remember(anna, team, fact)
	if answer, _ = stage.ask(id, question); answer.Memory != answers.None {
		t.Errorf("without preferences the answer says %q", answer.Memory)
	}
}

// Nobody has to do without an answer because K12 does not work, whatever is wrong there.
func TestAnAnswerSaysWhenNobodyKnowsThePreferences(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	stage.memory.Remember(anna, standin.Preference("Be brief."))
	id := stage.begin(anna)
	check := func(why string) {
		t.Helper()
		answer, _ := stage.ask(id, question)
		if answer.Outcome != answers.Answered || answer.Memory != answers.Unread {
			t.Errorf("%s: the answer is %+v", why, answer)
		}
		if used, there := stage.fields("f.answer")["memory"]; there {
			t.Errorf("%s: the chain has %v", why, used)
		}
	}
	for _, entry := range stage.memory.Errors.Entries() {
		stage.memory.Fail(entry.Code)
		check(entry.Code)
	}
	stage.memory.Fail("")
	stage.memory.Close("k12.halted.keys")
	check("a store that K18 does not open")
	stage.memory.Close("")
	stage.memory.Silence()
	check("no answer at all")
	stage.Collector.Await(t, "k05", "mycelvion.k05.preferences.unread", "k12.unavailable.not_built",
		"k12.halted.keys", "an answer does without the preferences of the person")
}

// rate says what a person thinks of an answer. It returns the status, and the code of a refusal.
func (s *stage) rate(person wire.Pseudonym, answer wire.ID, class, correction string) (int, string) {
	s.t.Helper()
	body := map[string]string{"class": class}
	if correction != "" {
		body["correction"] = correction
	}
	input := client.Input{Path: map[string]string{"answer": string(answer)}, Body: body}
	return s.call(person, "giveFeedback", input, nil)
}

// ratings returns how many events about ratings wait for the event transport.
func (s *stage) ratings() int {
	s.t.Helper()
	return s.count(`SELECT count(*) FROM outbox WHERE kind = 'event'
AND convert_from(content, 'UTF8')::jsonb ->> 'type' = 'k05.answer.feedback'
AND convert_from(content, 'UTF8')::jsonb #>> '{data,corrected}' = 'true'
AND convert_from(content, 'UTF8') NOT LIKE '%plane%'`)
}

func TestARatingReachesK12(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	wish := standin.Preference("Be brief.")
	stage.memory.Remember(anna, wish)
	answer, id := stage.ask("", question)
	stage.record(0)
	if status, code := stage.rate(anna, answer.ID, "wrong", "Take the plane."); status != http.StatusAccepted {
		t.Fatalf("the rating gets %d %s", status, code)
	}
	run := stage.Chain.Entries("f.answer")[0].Run
	want := standin.Feedback{
		Subject: anna, Purpose: "learn", Run: run, Class: "wrong", Answer: answer.ID, Correction: "Take the plane.",
		Used: []wire.ID{wish.ID},
	}
	if came := stage.memory.Feedback(); !reflect.DeepEqual(came, []standin.Feedback{want}) {
		t.Errorf("K12 gets %+v, not %+v", came, want)
	}
	if waiting := stage.ratings(); waiting != 1 {
		t.Errorf("%d events without the words of the person", waiting)
	}
	for who, each := range map[string]struct {
		person wire.Pseudonym
		answer wire.ID
	}{"somebody else": {ben, answer.ID}, "an unknown answer": {anna, wire.NewID()}} {
		if _, code := stage.rate(each.person, each.answer, "helpful", ""); code != "invalid.not_found" {
			t.Errorf("%s: the rating gets %q", who, code)
		}
	}
	if _, code := stage.rate(anna, answer.ID, "great", ""); code != "invalid.request" {
		t.Errorf("a class that does not exist gets %q", code)
	}
	if status, code := stage.call(anna, "deleteConversation", about(id), nil); status != http.StatusNoContent {
		t.Fatalf("the conversation is not gone: %d %s", status, code)
	}
	if _, code := stage.rate(anna, answer.ID, "helpful", ""); code != "invalid.not_found" {
		t.Errorf("an answer that is gone gets %q", code)
	}
	if came := stage.memory.Feedback(); len(came) != 1 {
		t.Errorf("K12 gets %d ratings", len(came))
	}
}

// What K12 has not taken does not count, and the person learns that.
func TestARatingThatK12DoesNotTake(t *testing.T) {
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."))
	answer, _ := stage.ask("", question)
	for _, entry := range stage.memory.Errors.Entries() {
		stage.memory.Fail(entry.Code)
		want := "unavailable.provider"
		switch class, _, _ := strings.Cut(entry.Code, "."); {
		case entry.Code == "invalid.not_found":
			// K12 does not know the run yet.
		case entry.Code == "unavailable.not_built" || entry.Code == "unavailable.deadline":
			want = entry.Code
		case class == "halted":
			want = "halted.provider"
		case class == "forbidden":
			want = "forbidden.denied"
		case class == "invalid" || class == "conflict":
			want = "internal.unexpected"
		}
		if _, code := stage.rate(anna, answer.ID, "wrong", "Take the plane."); code != want {
			t.Errorf("%s: the rating gets %q, not %s", entry.Code, code, want)
		}
	}
	if waiting := stage.ratings(); waiting != 0 {
		t.Errorf("%d events for ratings that nobody has taken", waiting)
	}
}
