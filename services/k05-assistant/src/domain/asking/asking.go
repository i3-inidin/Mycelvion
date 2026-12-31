// Package asking leads a question to its answer: a plan, the evidence, a draft and its checks (K05 LLD 2).
// Every question that the evidence chain knows gets an entry for its end there, whatever the end is.
package asking

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/checking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/conversations"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/preferences"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/protection"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/searching"
)

// Step is what the assistant does at a time.
type Step string

// The steps. Nobody hears of the verification, because it goes on beside the composition. What is measured
// under its name is the time that the checks take when the draft is complete already.
const (
	Planning     Step = "planning"
	Retrieval    Step = "retrieval"
	Composition  Step = "composition"
	Verification Step = "verification"
)

// Question is what a person asks.
type Question struct {
	Text string
	// Spaces are the knowledge spaces to search; none means all that the person may read.
	Spaces []string
	// Run is the run in which the question came.
	Run wire.ID
	// Direct says that nobody asks for the person, as far as the request shows it.
	Direct bool
}

// Listener hears of an answer while it is being made. An error ends the work.
type Listener interface {
	Step(step Step) error
	Claim(claim answers.Claim) error
}

// Asked is what the evidence chain gets to know of a question.
type Asked struct {
	Text    string
	Channel string
	// Class is the data class of the question before anybody has judged it.
	Class string
}

// Chain is the evidence chain. Without an entry there is neither work nor an answer (I-03).
type Chain interface {
	// Asked returns the entry that the end of the question names.
	Asked(ctx context.Context, asked Asked) (wire.EvidenceRef, error)
	Answered(ctx context.Context, result *Result) (wire.EvidenceRef, error)
}

// Reports gets to know how questions end.
type Reports interface{ Ended(result *Result) }

// Runs gets to know what has happened in the run of an answer that is kept, with the token of the person in the
// context. No answer waits for it.
type Runs interface {
	Record(ctx context.Context, result *Result)
}

// Parts are what an assistant works with.
type Parts struct {
	Models  models.Models
	Library searching.Library
	Memory  preferences.Memory
	Classes protection.Classes
	Chain   Chain
	Reports Reports
	Runs    Runs
}

// Assistant answers questions.
type Assistant struct {
	parts   Parts
	planner *planning.Planner
	checker *checking.Checker
}

// New returns an assistant.
func New(parts Parts) *Assistant {
	return &Assistant{parts, planning.New(parts.Models), checking.New(parts.Models)}
}

// Begin takes a question in a conversation and proves that it was asked. After that both Make and Finish have
// to be called, whatever happens.
func (a *Assistant) Begin(
	ctx context.Context, dialogue conversations.Dialogue, question Question,
) (*Work, error) {
	started := time.Now()
	current, err := a.parts.Classes.Catalogue()
	if err != nil {
		return nil, err
	}
	conversation := dialogue.Conversation()
	asked := planning.Question{
		Text: question.Text, Language: conversation.Language, Earlier: dialogue.Earlier(),
		Classes: conversation.Classes,
	}
	class, err := asked.Protection(current)
	if err != nil {
		return nil, err
	}
	entry, err := a.parts.Chain.Asked(ctx, Asked{question.Text, conversation.Channel, class.ID})
	if err != nil {
		return nil, err
	}
	answer := answers.Answer{ID: wire.NewID(), Question: question.Text, Asked: wire.At(started), MadeByAI: true}
	return &Work{
		with: a, dialogue: dialogue, question: question, asked: asked, current: current,
		result: Result{
			Run: question.Run, Asked: entry, Answer: answer, Class: class.ID, Started: started,
			Steps: map[Step]time.Duration{},
		},
	}, nil
}
