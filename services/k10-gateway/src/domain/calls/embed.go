// Calls for vectors (K10 LLD 2).

package calls

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// Embed returns one vector for each text. They count only together with what Done proves.
func (e *Engine) Embed(ctx context.Context, plan *Plan, texts []string) ([][]float32, *Done, error) {
	task := &embedding{carrier: e.Carrier, texts: texts}
	done, err := e.carryOut(ctx, plan, task)
	if err != nil {
		return nil, nil, err
	}
	return task.vectors, done, nil
}

// embedding is a call for vectors.
type embedding struct {
	carrier       Carrier
	texts, hidden []string
	vectors       [][]float32
}

// mask implements task. The placeholders have no numbers, so that the same text has the same vector in
// every call.
func (e *embedding) mask(ctx context.Context, finder masking.Finder) error {
	mask, err := masking.Of(ctx, finder, e.texts, false)
	if err != nil {
		return err
	}
	e.hidden = make([]string, len(e.texts))
	for index, text := range e.texts {
		e.hidden[index] = mask.Text(text)
	}
	return nil
}

// to returns the texts for a model.
func (e *embedding) to(candidate routing.Candidate) []string {
	if candidate.Unmasked() {
		return e.texts
	}
	return e.hidden
}

// sent implements task.
func (e *embedding) sent(candidate routing.Candidate) (wire.Hash, error) {
	return hashOf(e.to(candidate))
}

// work implements task.
func (e *embedding) work(ctx context.Context, candidate routing.Candidate, _ func()) (used, error) {
	answer, err := e.carrier.Embed(ctx, candidate.Offer, e.to(candidate))
	e.vectors = answer.Vectors
	return used{tokens: answer.Tokens}, err
}
