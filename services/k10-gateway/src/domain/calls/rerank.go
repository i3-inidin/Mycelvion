// Calls for scores (K10 LLD 2).

package calls

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/masking"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// Rerank returns how well each document answers the query. The scores count only together with what Done
// proves.
func (e *Engine) Rerank(ctx context.Context, plan *Plan, wanted Reranking) ([]float64, *Done, error) {
	task := &reranking{carrier: e.Carrier, open: wanted}
	done, err := e.carryOut(ctx, plan, task)
	if err != nil {
		return nil, nil, err
	}
	return task.scores, done, nil
}

// reranking is a call for scores.
type reranking struct {
	carrier      Carrier
	open, hidden Reranking
	scores       []float64
}

// mask implements task. The placeholders have numbers, although nothing is put back: only so can the model
// tell whether a document is about the person in the query or about another one.
func (r *reranking) mask(ctx context.Context, finder masking.Finder) error {
	mask, err := masking.Of(ctx, finder, append([]string{r.open.Query}, r.open.Documents...), true)
	if err != nil {
		return err
	}
	r.hidden = Reranking{mask.Text(r.open.Query), make([]string, len(r.open.Documents))}
	for index, document := range r.open.Documents {
		r.hidden.Documents[index] = mask.Text(document)
	}
	return nil
}

// to returns the query and the documents for a model.
func (r *reranking) to(candidate routing.Candidate) Reranking {
	if candidate.Unmasked() {
		return r.open
	}
	return r.hidden
}

// sent implements task.
func (r *reranking) sent(candidate routing.Candidate) (wire.Hash, error) {
	return hashOf(r.to(candidate))
}

// work implements task.
func (r *reranking) work(ctx context.Context, candidate routing.Candidate, _ func()) (used, error) {
	answer, err := r.carrier.Rerank(ctx, candidate.Offer, r.to(candidate))
	r.scores = answer.Scores
	return used{tokens: answer.Tokens}, err
}
