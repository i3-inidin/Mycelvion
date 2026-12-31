// Tests of the way from a question to its end.

package asking_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/checking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

func TestAQuestionGetsItsAnswer(t *testing.T) {
	stage := newStage(t)
	answer, err := stage.ask(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := answers.Answer{
		ID: answer.ID, Question: "Who?", Asked: answer.Asked, Outcome: answers.Answered, MadeByAI: true,
		Claims: answer.Claims, Status: answers.Authoritative, Complete: answers.Complete, Memory: answers.None,
		Evidence: wire.EvidenceRef{Sequence: 7},
	}
	if !reflect.DeepEqual(*answer, want) || len(answer.Claims) != 1 {
		t.Errorf("the answer is %+v", answer)
	}
	if !slices.Equal(stage.heard, []string{"planning", "retrieval", "composition", "Everybody does."}) {
		t.Errorf("the listener hears %q", stage.heard)
	}
	turn := conversations.Turn{Run: "r1", Class: "internal", Answer: want}
	if !reflect.DeepEqual(stage.kept, []conversations.Turn{turn}) {
		t.Errorf("kept is %+v", stage.kept)
	}
	notice := conversations.Notice{
		Task: "answer", QuestionClass: "simple", Dropped: 1, Latency: stage.notices[0].Latency,
	}
	if stage.notices[0] != notice || notice.Latency <= 0 {
		t.Errorf("announced is %+v", stage.notices[0])
	}
}

func TestAQuestionIsProvenAndMeasured(t *testing.T) {
	stage := newStage(t)
	if _, err := stage.ask(t.Context()); err != nil {
		t.Fatal(err)
	}
	if stage.asked[0] != (asking.Asked{Text: "Who?", Channel: "web", Class: "confidential"}) {
		t.Errorf("the chain gets %+v for the question", stage.asked[0])
	}
	proven, reported := stage.ended()
	if proven.Asked.Sequence != 6 || proven.Task != models.Answer || proven.Class != "internal" ||
		proven.QuestionClass != planning.Simple ||
		!maps.Equal(proven.Dropped, map[checking.Drop]int{checking.Invented: 1}) {
		t.Errorf("the chain gets %+v for the answer", proven)
	}
	if len(reported.Steps) != 4 || reported.FirstClaim <= 0 || reported.FirstClaim > reported.Duration {
		t.Errorf("measured is %+v", reported)
	}
}

// A model sees a text only in an order with the class of the highest one.
func TestTheHighestClassDecidesWhichModelMaySeeIt(t *testing.T) {
	stage := newStage(t)
	higher := stage.hits[0]
	higher.ID, higher.Class = "p2", "confidential"
	stage.hits = append(stage.hits, higher)
	if _, err := stage.ask(t.Context()); err != nil {
		t.Fatal(err)
	}
	if plan, draft := stage.orders[0].Class, stage.orders[1].Class; plan != "confidential" || draft != "confidential" {
		t.Errorf("the plan has the class %q, the draft %q", plan, draft)
	}
	if stage.kept[0].Class != "confidential" {
		t.Errorf("the turn has the class %q", stage.kept[0].Class)
	}
}

func TestAnUnknownClassIsShownToNoModel(t *testing.T) {
	stage := newStage(t)
	stage.hits[0].Class = "new"
	answer, err := stage.ask(t.Context())
	if err != nil || answer.Outcome != answers.Unavailable || answer.Unavailable != answers.Knowledge {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	if len(stage.orders) != 1 {
		t.Errorf("the models got %d orders", len(stage.orders))
	}
}

func TestWithoutEvidenceNobodyWrites(t *testing.T) {
	stage := newStage(t)
	stage.hits = nil
	answer, err := stage.ask(t.Context())
	if err != nil || answer.Outcome != answers.Abstained || answer.Abstention != answers.NoEvidence {
		t.Errorf("the answer is %+v, %v", answer, err)
	}
	if len(stage.orders) != 1 || len(stage.kept) != 1 {
		t.Errorf("%d orders, %d turns", len(stage.orders), len(stage.kept))
	}
}

func TestWhatDoesNotWorkIsSaidInTheAnswer(t *testing.T) {
	for name, each := range map[string]struct {
		part  string
		fault error
		want  answers.Answer
	}{
		"a model for the plan": {
			"plan", &answers.Failure{Part: answers.Model, Cause: errors.New("down")},
			answers.Answer{Outcome: answers.Unavailable, Unavailable: answers.Model},
		},
		"no model for the plan":  {"plan", answers.ErrNoModel, notAllowed},
		"no model for the draft": {"draft", answers.ErrNoModel, notAllowed},
		"the knowledge": {
			"search", &answers.Failure{Part: answers.Knowledge, Cause: errors.New("down")},
			answers.Answer{Outcome: answers.Unavailable, Unavailable: answers.Knowledge},
		},
		"the budget": {
			"draft", &answers.Failure{Part: answers.Budget, Cause: errors.New("used up")},
			answers.Answer{Outcome: answers.Unavailable, Unavailable: answers.Budget},
		},
	} {
		stage := newStage(t)
		stage.faults[each.part] = each.fault
		answer, err := stage.ask(t.Context())
		if err != nil || answer.Outcome != each.want.Outcome || answer.Unavailable != each.want.Unavailable ||
			answer.Abstention != each.want.Abstention || len(answer.Claims) != 0 || len(stage.kept) != 1 {
			t.Errorf("%s: the answer is %+v, %v", name, answer, err)
		}
		proven, _ := stage.ended()
		abstained := each.want.Outcome == answers.Abstained
		if (proven.Cause == nil) != abstained || proven.Refused != nil {
			t.Errorf("%s: the cause is %v, refused %v", name, proven.Cause, proven.Refused)
		}
	}
}

// notAllowed is the end when no model may take the data class.
var notAllowed = answers.Answer{Outcome: answers.Abstained, Abstention: answers.NotAllowedModel}

func TestARefusalIsNoAnswer(t *testing.T) {
	refused := errors.New("refused")
	for _, part := range []string{"plan", "search", "draft"} {
		stage := newStage(t)
		stage.faults[part] = refused
		if answer, err := stage.ask(t.Context()); answer != nil || !errors.Is(err, refused) || len(stage.kept) != 0 {
			t.Errorf("%s: the answer is %+v, %v", part, answer, err)
		}
		proven, _ := stage.ended()
		if !errors.Is(proven.Cause, refused) || proven.Answer.Outcome != answers.Unavailable {
			t.Errorf("%s: the chain gets %+v", part, proven)
		}
	}
}

func TestAnEndFromOutside(t *testing.T) {
	halted := errors.New("halted")
	for name, end := range map[string]error{"a halt": halted, "the caller leaves": context.Canceled} {
		stage := newStage(t)
		stage.holds = "search"
		ctx, stop := context.WithCancelCause(t.Context())
		time.AfterFunc(20*time.Millisecond, func() { stop(end) })
		if answer, err := stage.ask(ctx); answer != nil || !errors.Is(err, end) || len(stage.kept) != 0 {
			t.Errorf("%s: the answer is %+v, %v", name, answer, err)
		}
		if proven, _ := stage.ended(); !errors.Is(proven.Cause, end) {
			t.Errorf("%s: the chain gets %v", name, proven.Cause)
		}
	}
}

func TestTheTimeIsUp(t *testing.T) {
	for part, missing := range map[string]answers.Missing{
		"plan": answers.Model, "search": answers.Knowledge, "draft": answers.Model,
	} {
		stage := newStage(t)
		stage.holds = part
		ctx, end := context.WithTimeout(t.Context(), 20*time.Millisecond)
		answer, err := stage.ask(ctx)
		end()
		if err != nil || answer.Outcome != answers.Unavailable || answer.Unavailable != missing ||
			len(stage.kept) != 1 {
			t.Errorf("%s: the answer is %+v, %v", part, answer, err)
		}
		if proven, _ := stage.ended(); !errors.Is(proven.Cause, context.DeadlineExceeded) {
			t.Errorf("%s: the chain gets %v", part, proven.Cause)
		}
	}
}

func TestWithoutProofThereIsNoAnswer(t *testing.T) {
	halted := errors.New("halted")
	stage := newStage(t)
	stage.faults["asked"] = halted
	if _, err := stage.ask(t.Context()); !errors.Is(err, halted) || len(stage.orders) != 0 {
		t.Errorf("without an entry for the question: %v, %d orders", err, len(stage.orders))
	}
	stage = newStage(t)
	stage.faults["answered"] = halted
	if answer, err := stage.ask(t.Context()); answer != nil || !errors.Is(err, halted) || len(stage.kept) != 0 {
		t.Errorf("without an entry for the answer: %+v, %v, %d turns", answer, err, len(stage.kept))
	}
	stage = newStage(t)
	stage.faults["keep"] = halted
	if answer, err := stage.ask(t.Context()); answer != nil || !errors.Is(err, halted) {
		t.Errorf("an answer that is not kept: %+v, %v", answer, err)
	}
	if _, reported := stage.ended(); reported.Answer.Outcome != answers.Unavailable || reported.Refused == nil {
		t.Errorf("reported is %+v", reported)
	}
	stage = newStage(t)
	stage.faults["catalogue"] = halted
	if _, err := stage.ask(t.Context()); !errors.Is(err, halted) || len(stage.asked) != 0 {
		t.Errorf("without a catalogue: %v, %d entries", err, len(stage.asked))
	}
}
