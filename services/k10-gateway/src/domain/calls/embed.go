// Calls for vectors (K10 LLD 2).

package calls

import (
	"context"

	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// Embed returns one vector for each text. They count only together with what Done proves.
func (e *Engine) Embed(ctx context.Context, plan *Plan, texts []string) ([][]float32, *Done, error) {
	var vectors [][]float32
	done, err := e.carryOut(ctx, plan, func(
		ctx context.Context, candidate routing.Candidate, heard func(),
	) (used, error) {
		answer, err := e.Carrier.Embed(ctx, candidate.Offer, texts)
		if err != nil {
			return used{}, err
		}
		heard()
		vectors = answer.Vectors
		return used{tokens: answer.Tokens}, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return vectors, done, nil
}
