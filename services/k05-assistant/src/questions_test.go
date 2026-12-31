// Tests of questions, from the request to the evidence chain and into the conversation.

package main

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/tests/standin"
)

// asked returns the input of a question, into a conversation or into a new one.
func asked(id wire.ID, question string) (operation string, input client.Input) {
	if id == "" {
		return "askNew", client.Input{Body: map[string]string{"question": question, "channel": "web"}}
	}
	input = about(id)
	input.Body = map[string]string{"question": question}
	return "ask", input
}

// ask asks a question of anna and returns the answer with its conversation.
func (s *stage) ask(id wire.ID, question string) (answers.Answer, wire.ID) {
	s.t.Helper()
	var answer answers.Answer
	operation, input := asked(id, question)
	output, err := s.as(callctx.Token{Subject: anna}).Call(servicetest.Run(s.t), operation, input, &answer)
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", question, err, strings.Join(s.unit.Log.Messages(), "\n"))
	}
	if place, isNew := strings.CutPrefix(output.Header.Get("Location"), "/v1/conversations/"); isNew {
		id = wire.ID(place)
	}
	return answer, id
}

// event is one event of a stream.
type event struct {
	name string
	data []byte
}

// listen asks a question as a stream. It returns the events and the error that is not the end after done.
func (s *stage) listen(id wire.ID, question string) ([]event, error) {
	s.t.Helper()
	var heard []event
	done := errors.New("done")
	input := about(id)
	input.Body = map[string]any{"question": question, "stream": true}
	calls := s.as(callctx.Token{Subject: anna})
	// A little more than the pause between two signs of life.
	const silence = 8 * time.Second
	err := calls.Watch(servicetest.Run(s.t), "ask", input, silence, func(name string, data []byte) error {
		heard = append(heard, event{name, slices.Clone(data)})
		if name == "done" {
			return done
		}
		return nil
	})
	if errors.Is(err, done) {
		err = nil
	}
	return heard, err
}

// fields returns what the chain has in the last entry of a type, about something that anna did.
func (s *stage) fields(kind string) map[string]any {
	s.t.Helper()
	return s.written(kind, anna)
}

// written returns the fields of the last entry of a type. The entry names a person, or nobody when the unit
// did something of its own accord.
func (s *stage) written(kind string, person wire.Pseudonym) map[string]any {
	s.t.Helper()
	entries := s.Chain.Entries(kind)
	if len(entries) == 0 {
		s.t.Fatalf("the chain has no %s", kind)
	}
	last := entries[len(entries)-1]
	if last.Principal != person {
		s.t.Errorf("%s names %q", kind, last.Principal)
	}
	var found map[string]any
	if err := json.Unmarshal(last.Fields, &found); err != nil {
		s.t.Fatal(err)
	}
	return found
}

func TestAQuestionIsAnsweredFromWhatIsThere(t *testing.T) {
	t.Parallel()
	stage := start(t)
	document := standin.Original("Take the train.")
	stage.knowledge.Release(document)
	answer, id := stage.ask("", "How do I travel?")
	want := answers.Claim{Text: "Take the train.", Status: answers.Authoritative, Citations: []answers.Citation{{
		Passage: document.ID, Original: document.Anchor.Object, Title: document.Title, Link: document.Source.Link,
		Quote: "Take the train.", Status: answers.Authoritative, Route: "index", Modified: document.Modified,
		Evidence: document.Evidence,
	}}}
	if answer.Outcome != answers.Answered || !answer.MadeByAI || answer.Status != answers.Authoritative ||
		answer.Complete != answers.Complete || !reflect.DeepEqual(answer.Claims, []answers.Claim{want}) {
		t.Errorf("the answer is %+v", answer)
	}
	if search := stage.knowledge.Searches()[0]; search.Subject != anna || search.Query != "How do I travel?" {
		t.Errorf("K09 was asked %+v", search)
	}
	for _, kind := range []standin.Kind{standin.Plan, standin.Draft, standin.Judgement} {
		if orders := stage.models.Orders(kind); len(orders) != 1 || orders[0].Subject != anna {
			t.Errorf("K10 got the orders %+v", orders)
		}
	}
	question := stage.fields("f.question")
	if question["channel"] != "web" || question["data_class"] != "confidential" ||
		question["question_hash"] != string(wire.SHA256([]byte("How do I travel?"))) {
		t.Errorf("f.question has %v", question)
	}
	stage.sameAsKept(id, answer)
	if waiting := stage.count(`SELECT count(*) FROM outbox WHERE kind = 'event'
AND convert_from(content, 'UTF8')::jsonb ->> 'type' = 'k05.answer.delivered'
AND convert_from(content, 'UTF8')::jsonb #>> '{data,answer}' = $1`, string(answer.ID)); waiting != 1 {
		t.Errorf("%d events wait", waiting)
	}
}

// sameAsKept checks the entry of the last answer against what its conversation shows: the same answer without
// the text of sources, and with the hash that the chain has.
func (s *stage) sameAsKept(id wire.ID, answer answers.Answer) {
	s.t.Helper()
	var found struct {
		Turns []answers.Answer `json:"turns"`
	}
	if status, code := s.call(anna, "getConversation", about(id), &found); status != http.StatusOK {
		s.t.Fatalf("the conversation: %d %s", status, code)
	}
	kept := found.Turns[len(found.Turns)-1]
	if !reflect.DeepEqual(kept, answer.Kept()) {
		s.t.Errorf("kept is %+v", kept)
	}
	reference := kept.Evidence
	kept.Evidence = wire.EvidenceRef{}
	text, err := wire.Canonical(kept)
	if err != nil {
		s.t.Fatal(err)
	}
	want := map[string]any{
		"answer_hash": string(wire.SHA256(text)), "outcome": "answered", "task": "answer", "question_class": "simple",
		"claims": 1.0, "dropped_claims": 0.0, "status": "authoritative", "abstained": false,
		"evidence": []any{answer.Claims[0].Citations[0].Evidence.Form()}, "question": s.lastQuestion(),
	}
	if entry := s.fields("f.answer"); !reflect.DeepEqual(entry, want) {
		s.t.Errorf("f.answer has %v, not %v", entry, want)
	}
	if reference.Sequence == 0 {
		s.t.Error("the answer does not name its entry")
	}
}

func TestAStreamHasStepsClaimsAndTheAnswer(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Release(standin.Original("Take the train."), standin.Original("Book early."))
	stage.models.Set(standin.Draft, func(order standin.Order) standin.Reply {
		return standin.Claims(order.Repeat(2)...)
	})
	heard, err := stage.listen(stage.begin(anna), "How do I travel?")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, each := range heard {
		names = append(names, each.name)
	}
	if !slices.Equal(names, []string{"status", "status", "status", "claim", "claim", "done"}) {
		t.Fatalf("the events are %q", names)
	}
	var answer answers.Answer
	var first answers.Claim
	if err := errors.Join(json.Unmarshal(heard[3].data, &first), json.Unmarshal(heard[5].data, &answer)); err != nil {
		t.Fatal(err)
	}
	if len(answer.Claims) != 2 || !reflect.DeepEqual(answer.Claims[0], first) {
		t.Errorf("the first claim is %+v, the answer %+v", first, answer)
	}
	if entry := stage.fields("f.answer"); entry["claims"] != 2.0 || entry["outcome"] != "answered" {
		t.Errorf("f.answer has %v", entry)
	}
}

func TestAQuestionUnderstandsItsConversation(t *testing.T) {
	t.Parallel()
	stage := start(t)
	document := standin.Original("Take the train.")
	stage.knowledge.Release(document)
	_, id := stage.ask("", "How do I travel?")
	stage.models.Set(standin.Plan, func(standin.Order) standin.Reply {
		return standin.JSON(map[string]any{
			"question": "How do I travel, in short?", "queries": []string{"travel"}, "task": "answer",
			"data_class": "internal", "earlier_sources": true, "remember": []string{},
		})
	})
	stage.knowledge.Find(func(standin.Search) standin.Hits { return standin.Hits{} })
	answer, _ := stage.ask(id, "Shorter, please.")
	if answer.Question != "Shorter, please." || len(answer.Claims) != 1 ||
		answer.Claims[0].Citations[0].Passage != document.ID {
		t.Errorf("the answer is %+v", answer)
	}
	orders := stage.models.Orders(standin.Plan)
	if history := orders[1].Context; len(orders[0].Context) != 0 || len(history) != 1 ||
		history[0].Text != "Question: How do I travel?\nAnswer:\n- Take the train." {
		t.Errorf("the plan of the second question sees %+v", history)
	}
	var draft struct {
		Question string `json:"question"`
	}
	last := stage.models.Orders(standin.Draft)[1]
	if last.Document(t, &draft); draft.Question != "How do I travel, in short?" || len(last.Context) != 2 {
		t.Errorf("the second answer is for %+v", last)
	}
}

func TestWhatSourcesDidNotSay(t *testing.T) {
	t.Parallel()
	stage := start(t)
	stage.knowledge.Find(func(standin.Search) standin.Hits {
		passages := []standin.Passage{standin.Original("Take the train.")}
		return standin.Hits{Completeness: "partial", Missing: []string{"imap"}, Passages: passages}
	})
	answer, _ := stage.ask("", "How do I travel?")
	if answer.Outcome != answers.Answered || answer.Complete != answers.Partial ||
		!slices.Equal(answer.MissingSourceTypes, []string{"imap"}) {
		t.Errorf("without all sources the answer is %+v", answer)
	}
	stage.knowledge.Find(func(standin.Search) standin.Hits { return standin.Hits{} })
	answer, _ = stage.ask("", "How do I fly?")
	if answer.Outcome != answers.Abstained || answer.Abstention != answers.NoEvidence || len(answer.Claims) != 0 {
		t.Errorf("without evidence the answer is %+v", answer)
	}
	if entry := stage.fields("f.answer"); entry["abstained"] != true || entry["abstention"] != "no_evidence" {
		t.Errorf("f.answer has %v", entry)
	}
	one, other := standin.Kept("reviewed", "Take the train."), standin.Kept("reviewed", "Take the plane.")
	one.Statement.Relations = []standin.Relation{{Kind: "contradicts", Statement: other.Statement.ID}}
	stage.knowledge.Find(func(standin.Search) standin.Hits {
		return standin.Hits{Passages: []standin.Passage{one, other}}
	})
	answer, _ = stage.ask("", "Train or plane?")
	if answer.Abstention != answers.Contradictory || len(answer.Conflicting) != 2 ||
		answer.Conflicting[1].Quote != "Take the plane." {
		t.Errorf("between two sources the answer is %+v", answer)
	}
}
