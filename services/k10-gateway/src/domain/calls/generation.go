// Calls for text (K10 LLD 2.2, 3.3 and 3.6).

package calls

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// maxAnswer bounds an answer in bytes. The longest one that a caller can order is far shorter, so a
// provider that sends more does not keep to its limit.
const maxAnswer = 4 << 20

var errLong = errors.New("the answer is longer than any that a caller can order")

// Part is the next piece of an answer: some text or one complete proposal. A part with neither shows
// that the model is at work on a proposal.
type Part struct {
	Text     string
	ToolCall *ToolCall
}

// End is how a complete answer ended. Tokens are missing when the provider gave no numbers.
type End struct {
	FinishReason string  `json:"finish_reason"`
	Tokens       *Tokens `json:"tokens"`
}

// Answer is what a model has written, as a message for the next question.
type Answer struct {
	Message      Message
	FinishReason string
}

// Generate lets a model answer a question. Every part goes to the audience as it comes, unless that is
// nil. What it has got cannot be taken back, so no other model follows then. The answer counts only
// together with what Done proves.
func (e *Engine) Generate(
	ctx context.Context, plan *Plan, question Question, audience func(Part) error,
) (*Answer, *Done, error) {
	task := &generation{carrier: e.Carrier, problems: e.Problems, question: question, audience: audience}
	done, err := e.carryOut(ctx, plan, task)
	if err != nil {
		return nil, nil, err
	}
	return &task.answer, done, nil
}

// generation is a call for text.
type generation struct {
	carrier  Carrier
	problems *problem.Catalogue
	question Question
	audience func(Part) error
	// hidden is the question without personal data, and values puts that back into the answer.
	hidden Question
	values *masking.Mask
	answer Answer
}

// mask implements task.
func (g *generation) mask(ctx context.Context, finder masking.Finder) (err error) {
	g.hidden, g.values, err = g.question.masked(ctx, finder)
	return err
}

// to returns the question for a model.
func (g *generation) to(candidate routing.Candidate) Question {
	if candidate.Unmasked() {
		return g.question.to(candidate.Model)
	}
	return g.hidden.to(candidate.Model)
}

// sent implements task.
func (g *generation) sent(candidate routing.Candidate) (wire.Hash, error) {
	return hashOf(g.to(candidate))
}

// work implements task.
func (g *generation) work(ctx context.Context, candidate routing.Candidate, heard func()) (used, error) {
	question, written := g.to(candidate), writing{heard: heard, audience: g.audience, problems: g.problems}
	if !candidate.Unmasked() {
		written.values = g.values
		written.back = g.values.Stream(question.ResponseFormat != nil && question.ResponseFormat.Type == ofSchema)
	}
	end, err := g.carrier.Generate(ctx, candidate.Offer, question, written.take)
	if err == nil {
		err = written.end()
	}
	g.answer = Answer{written.message(), end.FinishReason}
	output, fault := hashOf(g.answer.Message)
	if err == nil {
		err = fault
	}
	return used{tokens: end.Tokens, written: written.size, sent: written.sent, output: output}, err
}

// writing is the answer of one model as far as it has come.
type writing struct {
	heard    func()
	audience func(Part) error
	problems *problem.Catalogue
	// values and back put personal data back into an answer, if the model has got none.
	values *masking.Mask
	back   *masking.Stream

	text      strings.Builder
	proposals []ToolCall
	size      int
	// sent says that the audience has got something.
	sent bool
}

// take takes the next part from the model.
func (w *writing) take(part Part) error {
	w.heard()
	if w.back == nil {
		return w.add(part)
	}
	if part.ToolCall == nil {
		return w.add(Part{Text: w.back.Take(part.Text)})
	}
	if err := w.end(); err != nil {
		return err
	}
	restored, err := proposed([]ToolCall{*part.ToolCall}, func(text string) string {
		return w.values.Restore(text, false)
	})
	if err != nil {
		return err
	}
	return w.add(Part{ToolCall: &restored[0]})
}

// end adds what was held back, because no more text follows.
func (w *writing) end() error {
	if w.back == nil {
		return nil
	}
	return w.add(Part{Text: w.back.Rest()})
}

// add adds a part and hands it on.
func (w *writing) add(part Part) error {
	if part.Text == "" && part.ToolCall == nil {
		return nil
	}
	w.text.WriteString(part.Text)
	w.size += len(part.Text)
	if part.ToolCall != nil {
		w.proposals = append(w.proposals, *part.ToolCall)
		w.size += sizeOf(w.proposals[len(w.proposals)-1:])
	}
	if w.size > maxAnswer {
		return w.problems.New("unavailable.provider_failed", problem.WithCause(errLong))
	}
	if w.audience == nil {
		return nil
	}
	w.sent = true
	if err := w.audience(part); err != nil {
		return fmt.Errorf("the caller takes no more: %w: %w", context.Canceled, err)
	}
	return nil
}

// message returns what is written so far.
func (w *writing) message() Message {
	return Message{Role: assistant, Content: w.text.String(), ToolCalls: w.proposals}
}

// hashOf returns the hash of the canonical form of a question or an answer.
func hashOf(content any) (wire.Hash, error) {
	canonical, err := wire.Canonical(content)
	if err != nil {
		return "", fmt.Errorf("hash of a question or an answer: %w", err)
	}
	return wire.SHA256(canonical), nil
}
