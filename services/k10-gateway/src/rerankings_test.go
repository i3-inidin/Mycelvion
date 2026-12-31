// Tests of the calls for scores, from the caller to the unit that calls the providers and back.

package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
)

// scores is the answer for some documents.
type scores struct {
	Model    string           `json:"model"`
	Provider string           `json:"provider"`
	Scores   []float64        `json:"scores"`
	Usage    calls.Usage      `json:"usage"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// judge adds a model for scores that can read 100 tokens at a time.
func (s *stage) judge() {
	s.t.Helper()
	judge := model("judge", "example")
	judge.Capabilities, judge.ContextWindow, judge.MaxOutputTokens = []string{"rerank"}, 100, 0
	s.as("k01", administrator).add(nil, []catalogue.Model{judge})
	s.registry.admit("judge", "internal")
}

// rerank asks as K09 does for the employee which documents say where somebody works.
func (s *stage) rerank(documents ...string) (*scores, string) {
	s.t.Helper()
	body := object{
		"query": "Where does Anna Schmidt work?", "documents": documents, "data_class": "internal", "model": "judge",
	}
	var answer scores
	if _, code := s.as("k09", employee).call("rerank", client.Input{Body: body}, &answer); code != "" {
		return nil, code
	}
	return &answer, ""
}

func TestDocumentsGetScores(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.judge()
	answer, code := stage.rerank("Nobody knows.", "Anna Schmidt works in Main Street 5.", "")
	if code != "" {
		t.Fatal(code)
	}
	expected := &scores{
		"judge", "example", []float64{13, 32, 0}, calls.Usage{Input: 1_000, Cents: 0.3}, answer.Evidence,
	}
	if !reflect.DeepEqual(answer, expected) || answer.Evidence.Sequence == 0 {
		t.Errorf("answer %+v", answer)
	}
	// The model can still tell who a document is about, but not who that is.
	got := stage.outlet.got()[0]
	if got.Query != "Where does <PERSON_1> work?" || !slices.Equal(got.Documents, []string{
		"Nobody knows.", "<PERSON_1> works in <ADDRESS_1>.", "",
	}) {
		t.Errorf("the model got %q and %q", got.Query, got.Documents)
	}
	stage.clean()
	entry := stage.called()[0]
	if entry.Task != "rerank" || entry.Model != "judge" || !entry.Masked || entry.Result != "complete" {
		t.Errorf("entry %+v", entry)
	}
	if booked := stage.purse.only(); booked.Task != "rerank" || booked.State != "committed" || booked.Spent != 0.3 {
		t.Errorf("K16 has %+v", booked)
	}
}

// The model reads the query with one document at a time.
func TestOnlyTheLongestDocumentHasToFit(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.judge()
	if answer, code := stage.rerank(slices.Repeat([]string{"Nobody knows."}, 200)...); code != "" ||
		len(answer.Scores) != 200 {
		t.Errorf("many documents: %q", code)
	}
	if _, code := stage.rerank("short", strings.Repeat("long ", 60)); code != "k10.forbidden.no_model" {
		t.Errorf("a long document: %q", code)
	}
	if got := len(stage.outlet.got()); got != 1 {
		t.Errorf("the adapter got %d calls", got)
	}
}
