// Entries about questions and their answers.

package journal

import (
	"context"
	"fmt"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/asking"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/models"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/planning"
)

const (
	questionType = "f.question"
	answerType   = "f.answer"
)

// questionFields are those of f.question.
type questionFields struct {
	Channel   string    `json:"channel,omitzero"`
	Hash      wire.Hash `json:"question_hash"`
	DataClass string    `json:"data_class"`
}

// Asked implements asking.Chain.
func (j *Journal) Asked(ctx context.Context, asked asking.Asked) (wire.EvidenceRef, error) {
	return j.chain.Write(ctx, evidence.Entry{Type: questionType, Fields: questionFields{
		asked.Channel, wire.SHA256([]byte(asked.Text)), asked.Class,
	}})
}

// answerFields are those of f.answer.
type answerFields struct {
	Question      string             `json:"question"`
	Hash          wire.Hash          `json:"answer_hash,omitzero"`
	Evidence      []string           `json:"evidence"`
	Outcome       answers.Outcome    `json:"outcome"`
	Abstention    answers.Abstention `json:"abstention,omitzero"`
	Reason        string             `json:"reason,omitzero"`
	Task          models.Task        `json:"task,omitzero"`
	QuestionClass planning.Class     `json:"question_class,omitzero"`
	Claims        int                `json:"claims"`
	DroppedClaims int                `json:"dropped_claims"`
	Status        answers.Status     `json:"status,omitzero"`
	Abstained     bool               `json:"abstained"`
	Memory        []wire.ID          `json:"memory,omitempty"`
}

// Answered implements asking.Chain. A question that ends with an error has no answer that a hash could be of.
func (j *Journal) Answered(ctx context.Context, result *asking.Result) (wire.EvidenceRef, error) {
	answer := &result.Answer
	fields := answerFields{
		Question: result.Asked.Form(), Evidence: released(answer), Outcome: answer.Outcome,
		Abstention: answer.Abstention, Task: result.Task,
		QuestionClass: result.QuestionClass, Claims: len(answer.Claims), DroppedClaims: result.DroppedClaims(),
		Status: answer.Status, Abstained: answer.Outcome == answers.Abstained, Memory: result.Preferences,
	}
	if result.Cause != nil {
		fields.Reason = failures.Code(j.catalogue, result.Cause)
	}
	if result.Refused == nil {
		text, err := wire.Canonical(answer.Kept())
		if err != nil {
			return wire.EvidenceRef{}, fmt.Errorf("hash of an answer: %w", err)
		}
		fields.Hash = wire.SHA256(text)
	}
	return j.finish(ctx, fields)
}

// finish writes the end of a question. The key is the question, so K13 takes only one end for each.
func (j *Journal) finish(ctx context.Context, fields answerFields) (wire.EvidenceRef, error) {
	return j.chain.Write(ctx, evidence.Entry{Type: answerType, Key: fields.Question, Fields: fields})
}

// released returns the entries with which K09 has released what an answer shows, each once.
func released(answer *answers.Answer) []string {
	citations := slices.Concat(answer.Conflicting, answer.Differing)
	for _, claim := range answer.Claims {
		citations = append(citations, claim.Citations...)
	}
	found := []string{}
	for _, each := range citations {
		if form := each.Evidence.Form(); !slices.Contains(found, form) {
			found = append(found, form)
		}
	}
	return found
}
