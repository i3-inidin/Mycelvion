// The stage of the tests: everything an assistant works with is in the hands of the test.

package asking_test

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/catalogue"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/passages"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
)

const (
	aPlan = `{"question": "Who takes the train?", "queries": ["train rules"], "task": "answer",
	"data_class": "public", "earlier_sources": false, "remember": []}`
	aDraft = `{"insufficient": false, "contradiction": null, "claims": [
	{"text": "Everybody does.", "passages": ["p1"]}, {"text": "Nobody flies.", "passages": ["p9"]}]}`
)

// stage has the parts of an assistant and writes down what they get. A fault is for one part by its name:
// catalogue, asked, recall, plan, store, search, draft, answered or keep.
type stage struct {
	t        *testing.T
	question asking.Question
	channel  string
	// plan is what the model makes of the question; empty means aPlan.
	plan   string
	faults map[string]error
	// takes is how long a part needs: one of those above, check for the check of a claim, or piece for each piece
	// of the draft. It is only for tests in which the time does not pass by itself.
	takes map[string]time.Duration
	// draft has the pieces in which the model writes the answer.
	draft []string
	// holds lets a part wait until its context ends.
	holds  string
	hits   []passages.Passage
	wishes []preferences.Preference

	orders  []models.Order
	asked   []asking.Asked
	proven  []asking.Result
	reports []asking.Result
	runs    []asking.Result
	kept    []conversations.Turn
	notices []conversations.Notice
	heard   []string
	// stored has the wishes that the memory got, each behind its key.
	stored []string
}

// newStage has one passage to find.
func newStage(t *testing.T) *stage {
	return &stage{
		t: t, question: asking.Question{Text: "Who?", Run: "r1", Direct: true}, channel: "web",
		draft: []string{aDraft}, faults: map[string]error{}, hits: []passages.Passage{{
			ID: "p1", Original: "o1", Text: "Everybody takes the train.", Status: answers.Authoritative,
			Class: "internal",
		}},
	}
}

// at returns the fault of a part, after the time that the part takes.
func (s *stage) at(ctx context.Context, part string) error {
	time.Sleep(s.takes[part])
	if s.holds == part {
		<-ctx.Done()
		// The part does not say why it has no answer.
		return &answers.Failure{Part: answers.Budget, Cause: errors.New("no answer")}
	}
	return s.faults[part]
}

func (s *stage) Catalogue() (*catalogue.Catalogue, error) {
	if s.faults["catalogue"] != nil {
		return nil, s.faults["catalogue"]
	}
	return catalogue.Read([]byte(`{"version": "1", "data_classes": [
		{"id": "public", "rank": 0, "live_check": "never", "description": "Published"},
		{"id": "internal", "rank": 1, "live_check": "never", "description": "For everyone"},
		{"id": "confidential", "rank": 2, "live_check": "when_available", "description": "For a group"}
	], "label_mapping": {"default_without_label": "confidential"}}`))
}

func (s *stage) Asked(ctx context.Context, asked asking.Asked) (wire.EvidenceRef, error) {
	s.asked = append(s.asked, asked)
	return wire.EvidenceRef{Sequence: 6}, s.at(ctx, "asked")
}

func (s *stage) Answered(ctx context.Context, result *asking.Result) (wire.EvidenceRef, error) {
	s.proven = append(s.proven, *result)
	return wire.EvidenceRef{Sequence: 7}, s.at(ctx, "answered")
}

func (s *stage) Ended(result *asking.Result) { s.reports = append(s.reports, *result) }

func (s *stage) Record(_ context.Context, result *asking.Result) { s.runs = append(s.runs, *result) }

func (s *stage) Search(ctx context.Context, _ searching.Query) (searching.Result, error) {
	return searching.Result{Passages: s.hits, Complete: true}, s.at(ctx, "search")
}

func (s *stage) Passage(context.Context, wire.ID) (*passages.Passage, error) {
	return nil, errors.New("nobody asks for an earlier source here")
}

func (s *stage) Preferences(ctx context.Context) ([]preferences.Preference, error) {
	return s.wishes, s.at(ctx, "recall")
}

func (s *stage) Remember(ctx context.Context, key, text string) (wire.ID, error) {
	s.stored = append(s.stored, key+" "+text)
	return "e9", s.at(ctx, "store")
}

func (s *stage) Ask(ctx context.Context, order models.Order, into any) error {
	if strings.Contains(string(order.Form.Schema()), "judgement") {
		time.Sleep(s.takes["check"])
		return json.Unmarshal([]byte(`{"judgement": "supported"}`), into)
	}
	s.orders = append(s.orders, order)
	if err := s.at(ctx, "plan"); err != nil {
		return err
	}
	return json.Unmarshal([]byte(cmp.Or(s.plan, aPlan)), into)
}

func (s *stage) Listen(ctx context.Context, order models.Order, take func(string) error) error {
	s.orders = append(s.orders, order)
	if err := s.at(ctx, "draft"); err != nil {
		return err
	}
	for _, piece := range s.draft {
		time.Sleep(s.takes["piece"])
		if err := take(piece); err != nil {
			return err
		}
	}
	return nil
}

func (s *stage) Conversation() conversations.Conversation {
	return conversations.Conversation{ID: "c1", Channel: s.channel, Language: "en", Questions: 1}
}

func (s *stage) Earlier() []conversations.Turn { return nil }

func (s *stage) Keep(ctx context.Context, turn conversations.Turn, notice conversations.Notice) error {
	s.kept, s.notices = append(s.kept, turn), append(s.notices, notice)
	return s.at(ctx, "keep")
}

func (s *stage) Step(step asking.Step) error {
	s.heard = append(s.heard, string(step))
	return nil
}

func (s *stage) Claim(claim answers.Claim) error {
	s.heard = append(s.heard, claim.Text)
	return nil
}

// ask takes a question from its beginning to its end. The context is that of the steps.
func (s *stage) ask(ctx context.Context) (*answers.Answer, error) {
	s.t.Helper()
	assistant := asking.New(asking.Parts{Models: s, Library: s, Memory: s, Classes: s, Chain: s, Reports: s, Runs: s})
	work, err := assistant.Begin(s.t.Context(), s, s.question)
	if err != nil {
		return nil, err
	}
	if work.Conversation() != "c1" {
		s.t.Errorf("the conversation is %s", work.Conversation())
	}
	work.Make(ctx, s)
	return work.Finish(s.t.Context())
}

// ended returns how the only question ended, for the chain and for the administrators. A question that the
// chain knows has exactly one end.
func (s *stage) ended() (proven, reported asking.Result) {
	s.t.Helper()
	if len(s.asked) != 1 || len(s.proven) != 1 || len(s.reports) != 1 {
		s.t.Fatalf("%d questions, %d ends and %d reports", len(s.asked), len(s.proven), len(s.reports))
	}
	if s.reports[0].Duration <= 0 || s.reports[0].Duration > time.Minute {
		s.t.Errorf("it took %s", s.reports[0].Duration)
	}
	return s.proven[0], s.reports[0]
}
