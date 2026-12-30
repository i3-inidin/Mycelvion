// Calls for text (K10 LLD 2.2, 3.3 and 3.6).

package calls

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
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
	var answer Answer
	done, err := e.carryOut(ctx, plan, func(
		ctx context.Context, candidate routing.Candidate, heard func(),
	) (used, error) {
		written := writing{heard: heard, audience: audience, problems: e.Problems}
		end, err := e.Carrier.Generate(ctx, candidate.Offer, question.to(candidate.Model), written.take)
		answer = Answer{written.message(), end.FinishReason}
		output, fault := hashOf(answer.Message)
		if err == nil {
			err = fault
		}
		return used{tokens: end.Tokens, written: written.size, sent: written.sent, output: output}, err
	})
	if err != nil {
		return nil, nil, err
	}
	return &answer, done, nil
}

// writing is the answer of one model as far as it has come.
type writing struct {
	heard    func()
	audience func(Part) error
	problems *problem.Catalogue

	text      strings.Builder
	proposals []ToolCall
	size      int
	// sent says that the audience has got something.
	sent bool
}

// take adds a part and hands it on.
func (w *writing) take(part Part) error {
	w.heard()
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

// hashOf returns the hash of the canonical form of a message.
func hashOf(message Message) (wire.Hash, error) {
	text, err := json.Marshal(message)
	if err != nil {
		return "", fmt.Errorf("encode an answer: %w", err)
	}
	canonical, err := wire.CanonicalJSON(text)
	if err != nil {
		return "", fmt.Errorf("hash of an answer: %w", err)
	}
	return wire.SHA256(canonical), nil
}
