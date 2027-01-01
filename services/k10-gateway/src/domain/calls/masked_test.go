// Tests of calls to models that must not have personal data.

package calls

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// abroad is a model that must not have personal data.
func abroad(id string) routing.Candidate { return candidate(id, 1, "internal", "confidential") }

func TestPersonalDataNeedsAMask(t *testing.T) {
	w := newWorld(t)
	w.answers["first"] = w.fails("unavailable.provider_failed")
	done, code := w.embed(t.Context(), abroad("first"), abroad("second"))
	if code != "" || !done.Masked || !w.proven[0].Masked || !slices.Equal(w.texts, []string{"text of <PERSON>"}) {
		t.Errorf("%q, done %+v, the model got %q", code, done, w.texts)
	}
	w.expect("mask", "reserve 1 for first", "begin first", "call first", "begin second", "call second",
		"commit 1 for second", "prove first:failed second:complete")
	if done, _ := w.embed(t.Context(), candidate("home", 1)); done.Masked || w.texts[0] != "text of Anna" {
		t.Errorf("done %+v, the model at home got %q", done, w.texts)
	}
}

// Without a mask only the models work that need none.
func TestTheMaskCanBeMissing(t *testing.T) {
	w := newWorld(t)
	w.broken["mask"] = errors.New("away")
	if _, code := w.embed(t.Context(), abroad("first"), abroad("second")); code != "k10.unavailable.masking" {
		t.Errorf("refused with %s", code)
	}
	w.expect("mask", "prove :refused")
	if left := w.proven[0].LeftOut; !slices.Equal(left, []string{"masking:first", "masking:second"}) {
		t.Errorf("left out %v", left)
	}
	if done, _ := w.embed(t.Context(), abroad("first"), candidate("home", 1)); done == nil || done.Model != "home" {
		t.Errorf("done %+v", done)
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	if _, code := w.embed(ctx, abroad("first"), candidate("home", 1)); code != "k10.internal.unexpected" {
		t.Errorf("a caller that has gone: %s", code)
	}
	w.expect("mask")
}

// The question of the tests has the name at every place that somebody can write to.
const (
	fullQuestion = `{"messages":[
		{"role":"system","content":"Anna asks."},
		{"role":"assistant","content":"","tool_calls":[
			{"id":"Anna","name":"Anna","arguments":{"name":"Anna","of":{"Anna":["<PERSON_4>",5,true,null]}}}]},
		{"role":"tool","content":"{\"found\":\"Anna\"}","tool_call_id":"Anna"}],
		"tools":[{"name":"Anna","description":"Finds Anna.","parameters":{"title":"Anna","type":"object",
			"properties":{"Anna":{"description":"Anna","enum":["Anna",1],"default":{"Anna":"Anna"}}},
			"required":["Anna"]}}],
		"response_format":{"type":"json_schema","schema":{"type":"object","description":"of Anna"}}}`
	hiddenQuestion = `{"messages":[
		{"role":"system","content":"<PERSON_5> asks."},
		{"role":"assistant","content":"","tool_calls":[
			{"id":"Anna","name":"Anna","arguments":{
				"name":"<PERSON_5>","of":{"<PERSON_5>":["<PERSON_4>",5,true,null]}}}]},
		{"role":"tool","content":"{\"found\":\"<PERSON_5>\"}","tool_call_id":"Anna"}],
		"tools":[{"name":"Anna","description":"Finds <PERSON_5>.","parameters":{"title":"<PERSON_5>","type":"object",
			"properties":{"Anna":{"description":"<PERSON_5>","enum":["<PERSON_5>",1],
				"default":{"<PERSON_5>":"<PERSON_5>"}}},
			"required":["Anna"]}}],
		"response_format":{"type":"json_schema","schema":{"type":"object","description":"of <PERSON_5>"}}}`
)

// read returns the question that a JSON document describes, in one form.
func read(t *testing.T, text string) Question {
	t.Helper()
	document := jsontext.Value(text)
	if err := document.Compact(); err != nil {
		t.Fatal(err)
	}
	var question Question
	if err := json.Unmarshal(document, &question); err != nil {
		t.Fatal(err)
	}
	return question
}

func TestAQuestionIsMaskedEverywhere(t *testing.T) {
	question := read(t, fullQuestion)
	masked, mask, err := question.masked(t.Context(), newWorld(t))
	if err != nil {
		t.Fatal(err)
	}
	if expected := read(t, hiddenQuestion); !reflect.DeepEqual(masked, expected) {
		t.Errorf("masked %+v\nexpected %+v", masked, expected)
	}
	if !reflect.DeepEqual(question, read(t, fullQuestion)) {
		t.Errorf("the question itself has changed: %+v", question)
	}
	if text := mask.Restore("<PERSON_5>", false); text != "Anna" {
		t.Errorf("restored %q", text)
	}
	question.Tools[0].Parameters = jsontext.Value(`{`)
	if _, _, err := question.masked(t.Context(), newWorld(t)); err == nil {
		t.Error("a broken document is masked")
	}
}

// suspicious takes every text as a whole for the name of a person.
type suspicious struct{}

func (suspicious) Find(_ context.Context, texts []string) ([][]masking.Finding, error) {
	found := make([][]masking.Finding, len(texts))
	for index, text := range texts {
		found[index] = []masking.Finding{{End: len(text), Kind: "PERSON"}}
	}
	return found, nil
}

// A program that looks for names can take a random mark for one, in one of the two lines around a passage and not
// in the other. A model would then not know where the passage ends, or which one it is.
func TestTheLinesAroundPassagesStay(t *testing.T) {
	const id = "0190b5b5-7c00-7000-8000-000000000001"
	question := Question{Messages: talk("user")}.With([]Passage{{ID: id, Text: "Anna came."}, {Text: "So did Ben."}})
	masked, mask, err := question.masked(t.Context(), suspicious{})
	if err != nil {
		t.Fatal(err)
	}
	got := masked.to(abroad("abroad").Model).Messages
	expected := fmt.Sprintf("%s\n\n[begin %s %s]\n<PERSON_2>\n[end %s %s]\n\n[begin 2 %s]\n<PERSON_3>\n[end 2 %s]",
		notice, id, question.mark, id, question.mark, question.mark, question.mark)
	if len(got) != 2 || got[0].Content != expected || got[1].Content != "<PERSON_1>" {
		t.Errorf("the model gets %+v, not\n%s", got, expected)
	}
	if text := mask.Restore("<PERSON_2> <PERSON_3>", false); text != "Anna came. So did Ben." {
		t.Errorf("restored %q", text)
	}
	if open := question.to(abroad("abroad").Model).Messages[0].Content; !strings.Contains(open, "\nAnna came.\n") {
		t.Errorf("the question itself has changed: %s", open)
	}
}

// The caller gets the values back, whether the answer comes in parts or not, and as arguments of a tool.
func TestAnAnswerGetsTheValuesBack(t *testing.T) {
	w := newWorld(t)
	w.says["abroad"] = func(_ context.Context, take func(Part) error) error {
		proposal := ToolCall{ID: "c1", Name: "lookup", Arguments: jsontext.Value(`{"<PERSON_1>":"for <PERSON_1>"}`)}
		return errors.Join(take(Part{Text: "Ask <PER"}), take(Part{Text: "SON_1> or <PERSON_2> <"}),
			take(Part{ToolCall: &proposal}), take(Part{Text: "<PERSON"}))
	}
	var parts []string
	w.protocol = nil
	answer, done, err := w.Engine.Generate(t.Context(), &Plan{
		call:  Call{Call: routing.Call{Task: "answer", DataClass: "internal", Input: 1_000}},
		route: routing.Route{Candidates: []routing.Candidate{abroad("abroad")}},
	}, Question{Messages: []Message{{Role: user, Content: "Who is Anna?"}}}, func(part Part) error {
		if part.ToolCall != nil {
			part.Text = string(part.ToolCall.Arguments)
		}
		parts = append(parts, part.Text)
		return nil
	})
	if err != nil || !done.Masked || w.question.Messages[0].Content != "Who is <PERSON_1>?" {
		t.Fatalf("%v, done %+v, the model got %+v", err, done, w.question)
	}
	const arguments = `{"Anna":"for Anna"}`
	if answer.Message.Content != "Ask Anna or <PERSON_2> <<PERSON" ||
		string(answer.Message.ToolCalls[0].Arguments) != arguments {
		t.Errorf("answer %+v", answer.Message)
	}
	if !slices.Equal(parts, []string{"Ask ", "Anna or <PERSON_2> ", "<", arguments, "<PERSON"}) {
		t.Errorf("the caller got %q", parts)
	}
	if expected, err := hashOf(answer.Message); err != nil || w.proven[0].Output != expected {
		t.Errorf("entry %+v, %v", w.proven[0], err)
	}
}
