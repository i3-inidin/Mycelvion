// Calls for scores (K10 LLD 2).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
)

// rerankRequest is RerankRequest in the contract, rerankResult is its answer.
type (
	rerankRequest struct {
		calls.Reranking

		DataClass string `json:"data_class"`
		Model     string `json:"model"`
	}
	rerankResult struct {
		Model    string           `json:"model"`
		Provider string           `json:"provider"`
		Scores   []float64        `json:"scores"`
		Usage    calls.Usage      `json:"usage"`
		Evidence wire.EvidenceRef `json:"evidence"`
	}
)

// rerank returns how well documents answer a query. The model reads the query again with every document,
// so the tokens of all pairs count, and only the longest pair has to fit into it.
func (d *desk) rerank(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted rerankRequest
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	call := routing.Call{Task: "rerank", DataClass: wanted.DataClass}
	if wanted.Model != "" {
		call.Hint = catalogue.Fixed + wanted.Model
	}
	for _, document := range wanted.Documents {
		tokens := routing.Tokens(len(wanted.Query)+len(document), 0)
		call.Input, call.Longest = call.Input+tokens, max(call.Longest, tokens)
	}
	plan, err := d.plan(ctx, request, call)
	if err != nil {
		return nil, err
	}
	ctx, end := server.WhileOpen(ctx, d.gate, request.Call)
	defer end()
	scores, done, err := d.engine.Rerank(ctx, plan, wanted.Reranking)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, rerankResult{
		done.Model, done.Provider, scores, done.Usage, done.Evidence,
	}), nil
}
